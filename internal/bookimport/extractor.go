package bookimport

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type SourceFormat string

const (
	FormatMarkdown SourceFormat = "markdown"
	FormatCSV      SourceFormat = "csv"
	FormatTSV      SourceFormat = "tsv"
	FormatPDF      SourceFormat = "pdf"

	MaxImportFileBytes    = 50 * 1024 * 1024
	MaxPDFPages           = 600
	MinAvgCharsPerPDFPage = 50
)

var (
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrFileTooLarge         = errors.New("file exceeds maximum size")
	ErrPageLimitExceeded    = errors.New("pdf exceeds page limit")
	ErrNoExtractableItems   = errors.New("no extractable items")
)

var (
	pdfPagePattern    = regexp.MustCompile(`/Type\s*/Page\b`)
	pdfStreamPattern  = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\n?endstream`)
	pdfTextOpPattern  = regexp.MustCompile(`(?s)\((?:\\.|[^\\()])*\)\s*Tj|\[(?:\\.|[^\[\]])*\]\s*TJ|<[0-9A-Fa-f\s]+>\s*Tj`)
	pdfLiteralPattern = regexp.MustCompile(`\(((?:\\.|[^\\()])*)\)`)
	pdfHexPattern     = regexp.MustCompile(`<([0-9A-Fa-f\s]+)>`)
)

type ExtractionResult struct {
	Format         SourceFormat
	SourceChecksum string
	Text           string
	TableRows      [][]string
	PageCount      int
	UsedOCR        bool
	OCRConfidence  float64
	StripStats     StripStats
}

func DetectSourceFormat(filename string, raw []byte) (SourceFormat, error) {
	if len(raw) == 0 {
		return "", ErrUnsupportedMediaType
	}
	if len(raw) > MaxImportFileBytes {
		return "", ErrFileTooLarge
	}
	if bytes.HasPrefix(raw, []byte("%PDF-")) {
		return FormatPDF, nil
	}
	if isBinaryMagic(raw) || bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return "", ErrUnsupportedMediaType
	}

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".pdf":
		return "", ErrUnsupportedMediaType
	case ".tsv":
		return FormatTSV, nil
	case ".csv":
		return FormatCSV, nil
	case ".md", ".markdown", ".txt", "":
		return FormatMarkdown, nil
	default:
		return "", ErrUnsupportedMediaType
	}
}

func isBinaryMagic(raw []byte) bool {
	prefixes := [][]byte{
		{0x89, 'P', 'N', 'G'},
		{0xFF, 0xD8, 0xFF},
		{'G', 'I', 'F', '8'},
		{'P', 'K', 0x03, 0x04},
		{0x7F, 'E', 'L', 'F'},
		{'M', 'Z'},
	}
	for _, prefix := range prefixes {
		if bytes.HasPrefix(raw, prefix) {
			return true
		}
	}
	return false
}

func ExtractSource(
	ctx context.Context,
	filename string,
	raw []byte,
	ocr OCRRunner,
) (ExtractionResult, error) {
	format, err := DetectSourceFormat(filename, raw)
	if err != nil {
		return ExtractionResult{}, err
	}
	sum := sha256.Sum256(raw)
	checksum := hex.EncodeToString(sum[:])

	switch format {
	case FormatMarkdown:
		cleanText, stats, err := StripStream(bytes.NewReader(raw))
		if err != nil {
			return ExtractionResult{}, err
		}
		return ExtractionResult{
			Format:         format,
			SourceChecksum: checksum,
			Text:           cleanText,
			PageCount:      1,
			StripStats:     stats,
		}, nil
	case FormatCSV, FormatTSV:
		delimiter := ','
		if format == FormatTSV {
			delimiter = '\t'
		}
		reader := csv.NewReader(bytes.NewReader(raw))
		reader.Comma = delimiter
		reader.FieldsPerRecord = -1
		rows, err := reader.ReadAll()
		if err != nil {
			return ExtractionResult{}, err
		}
		return ExtractionResult{
			Format:         format,
			SourceChecksum: checksum,
			Text:           string(raw),
			TableRows:      rows,
			PageCount:      1,
			StripStats: StripStats{
				SourceChecksum: checksum,
				RawBytes:       int64(len(raw)),
				CleanTextBytes: int64(len(raw)),
			},
		}, nil
	case FormatPDF:
		return extractPDF(ctx, raw, checksum, ocr)
	default:
		return ExtractionResult{}, ErrUnsupportedMediaType
	}
}

func extractPDF(
	ctx context.Context,
	raw []byte,
	checksum string,
	ocr OCRRunner,
) (ExtractionResult, error) {
	pageCount := countPDFPages(raw)
	if pageCount > MaxPDFPages {
		return ExtractionResult{}, ErrPageLimitExceeded
	}
	if pageCount == 0 {
		pageCount = 1
	}

	text := extractPDFText(raw)
	avgChars := utf8.RuneCountInString(strings.TrimSpace(text)) / pageCount
	result := ExtractionResult{
		Format:         FormatPDF,
		SourceChecksum: checksum,
		Text:           text,
		PageCount:      pageCount,
		StripStats: StripStats{
			SourceChecksum: checksum,
			RawBytes:       int64(len(raw)),
			CleanTextBytes: int64(len(text)),
		},
	}

	if avgChars < MinAvgCharsPerPDFPage && ocr != nil {
		ocrRes, err := ocr.RunOCR(ctx, raw)
		if err != nil {
			return ExtractionResult{}, err
		}
		result.Text = ocrRes.Text
		result.UsedOCR = true
		result.OCRConfidence = ocrRes.Confidence
		result.StripStats.CleanTextBytes = int64(len(ocrRes.Text))
	}

	return result, nil
}

func countPDFPages(raw []byte) int {
	return len(pdfPagePattern.FindAll(raw, -1))
}

func extractPDFText(raw []byte) string {
	var out strings.Builder
	streams := pdfStreamPattern.FindAllSubmatch(raw, -1)
	for _, match := range streams {
		if len(match) < 2 {
			continue
		}
		streamBytes := decodePDFStream(match[1])
		extracted := parsePDFTextOperators(streamBytes)
		if extracted != "" {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(extracted)
		}
	}
	if out.Len() == 0 {
		extracted := parsePDFTextOperators(raw)
		out.WriteString(extracted)
	}
	return strings.TrimSpace(out.String())
}

func decodePDFStream(streamBytes []byte) []byte {
	reader, err := zlib.NewReader(bytes.NewReader(streamBytes))
	if err != nil {
		return streamBytes
	}
	defer func() { _ = reader.Close() }()
	decoded, err := io.ReadAll(io.LimitReader(reader, MaxImportFileBytes))
	if err != nil {
		return streamBytes
	}
	return decoded
}

func parsePDFTextOperators(stream []byte) string {
	ops := pdfTextOpPattern.FindAll(stream, -1)
	if len(ops) == 0 {
		return ""
	}
	var lines strings.Builder
	for _, op := range ops {
		var line strings.Builder
		for _, lit := range pdfLiteralPattern.FindAllSubmatch(op, -1) {
			if len(lit) >= 2 {
				line.WriteString(unescapePDFLiteral(lit[1]))
			}
		}
		for _, hx := range pdfHexPattern.FindAllSubmatch(op, -1) {
			if len(hx) >= 2 {
				line.WriteString(decodePDFHexString(string(hx[1])))
			}
		}
		chunk := strings.TrimSpace(line.String())
		if chunk != "" {
			if lines.Len() > 0 {
				lines.WriteByte('\n')
			}
			lines.WriteString(chunk)
		}
	}
	return lines.String()
}

func unescapePDFLiteral(raw []byte) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' || i+1 >= len(raw) {
			b.WriteByte(raw[i])
			continue
		}
		i++
		switch raw[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '\\', '(', ')':
			b.WriteByte(raw[i])
		default:
			if raw[i] >= '0' && raw[i] <= '7' {
				end := i + 1
				for end < len(raw) && end < i+3 && raw[end] >= '0' && raw[end] <= '7' {
					end++
				}
				if val, err := strconv.ParseUint(string(raw[i:end]), 8, 8); err == nil {
					b.WriteByte(byte(val))
				}
				i = end - 1
			} else {
				b.WriteByte(raw[i])
			}
		}
	}
	return b.String()
}

func decodePDFHexString(hexText string) string {
	cleaned := strings.Join(strings.Fields(hexText), "")
	if len(cleaned)%2 == 1 {
		cleaned += "0"
	}
	decoded, err := hex.DecodeString(cleaned)
	if err != nil {
		return ""
	}
	if len(decoded) >= 2 && decoded[0] == 0xFE && decoded[1] == 0xFF {
		u16 := make([]uint16, 0, (len(decoded)-2)/2)
		for i := 2; i+1 < len(decoded); i += 2 {
			u16 = append(u16, uint16(decoded[i])<<8|uint16(decoded[i+1]))
		}
		return string(utf16.Decode(u16))
	}
	return string(decoded)
}

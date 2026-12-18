package bookimport

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

func ValidateVisibility(visibility string) error {
	if visibility != domain.VisibilityPrivate && visibility != domain.VisibilityPublic {
		return fmt.Errorf("invalid visibility %q: must be private or public", visibility)
	}
	return nil
}

func ParseReader(spec BookSpec, visibility string, r io.Reader) (ParsedBook, error) {
	if err := ValidateVisibility(visibility); err != nil {
		return ParsedBook{}, err
	}

	cleanText, stats, err := StripStream(r)
	if err != nil {
		return ParsedBook{}, err
	}

	candidates := parseCandidatesByKind(spec.ParserKind, cleanText)
	bookID := DeterministicUUID(spec.Slug)
	items, counts, err := BuildValidatedItems(bookID, spec.Slug, candidates)
	if err != nil {
		return ParsedBook{}, err
	}

	book := domain.ContentBook{
		ID:               bookID,
		Slug:             spec.Slug,
		SourceChecksum:   stats.SourceChecksum,
		Title:            spec.Title,
		Kind:             spec.Kind,
		Level:            spec.Level,
		Visibility:       visibility,
		Version:          1,
		ItemCount:        counts.OKTotal,
		NeedsReviewCount: counts.NeedsReviewCount,
		PayloadBytes:     counts.PayloadBytes,
		UpdatedAt:        time.Now().UTC(),
	}

	report := BookReport{
		Slug:                  spec.Slug,
		Title:                 spec.Title,
		Kind:                  spec.Kind,
		Level:                 spec.Level,
		Visibility:            visibility,
		SourceChecksum:        stats.SourceChecksum,
		RawBytes:              stats.RawBytes,
		StrippedImageCount:    stats.StrippedImageCount,
		StrippedImageBytes:    stats.StrippedImageBytes,
		CleanTextBytes:        stats.CleanTextBytes,
		OKCountsByType:        counts.OKCountsByType,
		OKTotal:               counts.OKTotal,
		NeedsReviewCount:      counts.NeedsReviewCount,
		DuplicateSkippedCount: counts.DuplicateSkippedCount,
		PayloadBytes:          counts.PayloadBytes,
	}

	return ParsedBook{
		Book:   book,
		Items:  items,
		Report: report,
	}, nil
}

func ParseFile(spec BookSpec, visibility string, filePath string) (ParsedBook, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return ParsedBook{}, err
	}
	defer file.Close()
	return ParseReader(spec, visibility, file)
}

func ParseDirectory(dir string, visibility string) ([]ParsedBook, ImportReport, error) {
	if err := ValidateVisibility(visibility); err != nil {
		return nil, ImportReport{}, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, ImportReport{}, err
	}
	if !info.IsDir() {
		return nil, ImportReport{}, fmt.Errorf("%q is not a directory", dir)
	}

	var parsedBooks []ParsedBook
	report := ImportReport{}

	for _, spec := range KnownBookSpecs() {
		fullPath := filepath.Join(dir, spec.Filename)
		if _, statErr := os.Stat(fullPath); os.IsNotExist(statErr) {
			continue
		}
		parsed, parseErr := ParseFile(spec, visibility, fullPath)
		if parseErr != nil {
			return nil, report, fmt.Errorf("%s: %w", spec.Filename, parseErr)
		}
		parsedBooks = append(parsedBooks, parsed)
		appendBookReport(&report, parsed.Report)
	}

	if len(parsedBooks) == 0 {
		return nil, report, fmt.Errorf("no known reference markdown books found in %q", dir)
	}
	return parsedBooks, report, nil
}

func parseCandidatesByKind(kind ParserKind, cleanText string) []CandidateItem {
	switch kind {
	case ParserVocab1500:
		return ParseVocab1500(cleanText)
	case ParserKIIP:
		return ParseKIIP(cleanText)
	case ParserByonGrammar:
		return ParseByonGrammar(cleanText)
	case ParserImageOnly:
		return nil
	default:
		return nil
	}
}

func appendBookReport(summary *ImportReport, book BookReport) {
	summary.Books = append(summary.Books, book)
	summary.TotalRawBytes += book.RawBytes
	summary.TotalStrippedImageCount += book.StrippedImageCount
	summary.TotalStrippedImageBytes += book.StrippedImageBytes
	summary.TotalCleanTextBytes += book.CleanTextBytes
	summary.TotalOK += book.OKTotal
	summary.TotalNeedsReview += book.NeedsReviewCount
	summary.TotalPayloadBytes += book.PayloadBytes
}

package bookimport

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const streamBufferBytes = 64 * 1024

var (
	markdownInlineImagePattern = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	markdownRefImagePattern    = regexp.MustCompile(`!\[[^\]]*\]\[[^\]]*\]`)
	htmlImageTagPattern        = regexp.MustCompile(`(?i)<(?:img|image)\b[^>]*>`)
	rawDataImagePattern        = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=]+`)
)

func StripStream(r io.Reader) (string, StripStats, error) {
	hasher := sha256.New()
	reader := bufio.NewReaderSize(io.TeeReader(r, hasher), streamBufferBytes)
	var cleanBuilder strings.Builder
	var stats StripStats

	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			stats.RawBytes += int64(len(line))
			cleaned, count, strippedBytes := stripImagesFromLine(line)
			stats.StrippedImageCount += count
			stats.StrippedImageBytes += strippedBytes
			if cleaned != "" {
				cleanBuilder.WriteString(cleaned)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", stats, err
		}
	}

	normalized := norm.NFC.String(cleanBuilder.String())
	stats.SourceChecksum = hex.EncodeToString(hasher.Sum(nil))
	stats.CleanTextBytes = int64(len(normalized))
	return normalized, stats, nil
}

func stripImagesFromLine(line string) (string, int, int64) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return line, 0, 0
	}
	if isWholeLineDataImage(trimmed) {
		return "", 1, int64(len(trimmed))
	}

	totalCount := 0
	var totalBytes int64
	current := line

	if strings.Contains(current, "data:image/") {
		var count int
		var removed int64
		current, count, removed = stripInlineDataImages(current)
		totalCount += count
		totalBytes += removed
	}

	for _, pattern := range []*regexp.Regexp{
		markdownInlineImagePattern,
		markdownRefImagePattern,
		htmlImageTagPattern,
		rawDataImagePattern,
	} {
		var count int
		var removed int64
		current, count, removed = stripByRegexp(current, pattern)
		totalCount += count
		totalBytes += removed
	}

	if totalCount > 0 && strings.TrimSpace(current) == "" {
		return "", totalCount, totalBytes
	}
	return current, totalCount, totalBytes
}

func isWholeLineDataImage(trimmed string) bool {
	if strings.HasPrefix(trimmed, "![") && strings.Contains(trimmed, "](data:image/") && strings.HasSuffix(trimmed, ")") {
		return true
	}
	if strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, "]: data:image/") {
		return true
	}
	if strings.HasPrefix(trimmed, "data:image/") && !strings.ContainsAny(trimmed, " \t") {
		return true
	}
	return false
}

func stripInlineDataImages(line string) (string, int, int64) {
	var out strings.Builder
	count := 0
	var removed int64
	pos := 0

	for pos < len(line) {
		idx := strings.Index(line[pos:], "data:image/")
		if idx < 0 {
			out.WriteString(line[pos:])
			break
		}
		absIdx := pos + idx
		start, end := locateDataImageBounds(line, absIdx)
		out.WriteString(line[pos:start])
		count++
		removed += int64(end - start)
		pos = end
	}

	return out.String(), count, removed
}

func locateDataImageBounds(line string, dataIdx int) (int, int) {
	start := dataIdx
	if dataIdx >= 2 && line[dataIdx-2:dataIdx] == "](" {
		if bangIdx := strings.LastIndex(line[:dataIdx], "!["); bangIdx >= 0 {
			start = bangIdx
		}
	}
	end := dataIdx + len("data:image/")
	for end < len(line) {
		ch := line[end]
		if ch == ')' {
			if start < dataIdx {
				end++
			}
			break
		}
		if ch == '"' || ch == '\'' || ch == '>' || ch == '\n' || ch == '\r' || ch == ' ' || ch == '\t' {
			break
		}
		end++
	}
	return start, end
}

func stripByRegexp(text string, pattern *regexp.Regexp) (string, int, int64) {
	matches := pattern.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text, 0, 0
	}
	var out strings.Builder
	var removed int64
	cursor := 0
	for _, m := range matches {
		out.WriteString(text[cursor:m[0]])
		removed += int64(m[1] - m[0])
		cursor = m[1]
	}
	out.WriteString(text[cursor:])
	return out.String(), len(matches), removed
}

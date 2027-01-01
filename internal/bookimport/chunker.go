package bookimport

import (
	"fmt"
	"regexp"
	"strings"
)

const fallbackChunkLineLimit = 120

var chapterHeadingPattern = regexp.MustCompile(`^(#{1,3}\s+.+|제\s*\d+\s*과.*|(?:Unit|Lesson|Chapter|Bab)\s+\d+.*)$`)

type ChapterChunk struct {
	Title string
	Body  string
}

func ChunkByChapters(text string) []ChapterChunk {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var chunks []ChapterChunk
	currentTitle := "Bab 1"
	var bodyLines []string
	foundHeading := false

	flush := func() {
		body := strings.TrimSpace(strings.Join(bodyLines, "\n"))
		if body == "" {
			bodyLines = nil
			return
		}
		chunks = append(chunks, ChapterChunk{
			Title: NormalizeText(currentTitle),
			Body:  body,
		})
		bodyLines = nil
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if chapterHeadingPattern.MatchString(trimmed) {
			if foundHeading || len(bodyLines) > 0 {
				flush()
			}
			foundHeading = true
			currentTitle = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			continue
		}
		bodyLines = append(bodyLines, rawLine)
	}
	flush()

	if foundHeading || len(lines) <= fallbackChunkLineLimit {
		if len(chunks) == 0 && strings.TrimSpace(normalized) != "" {
			return []ChapterChunk{{Title: "Bab 1", Body: strings.TrimSpace(normalized)}}
		}
		return chunks
	}

	var paged []ChapterChunk
	part := 1
	for start := 0; start < len(lines); start += fallbackChunkLineLimit {
		end := start + fallbackChunkLineLimit
		if end > len(lines) {
			end = len(lines)
		}
		body := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		if body == "" {
			continue
		}
		paged = append(paged, ChapterChunk{
			Title: fmt.Sprintf("Bagian %d", part),
			Body:  body,
		})
		part++
	}
	return paged
}

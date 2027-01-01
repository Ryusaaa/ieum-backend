package bookimport

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

var (
	mcqChoicePrefixPattern = regexp.MustCompile(`^([①②③④]|[1-4][).]|[A-Da-d][).])\s*(.+)$`)
	mcqAnswerPattern       = regexp.MustCompile(`(?i)^(?:정답|답|answer|kunci)\s*[:：]\s*(.+)$`)
	grammarMarkerPattern   = regexp.MustCompile(`(?i)^(?:문법|grammar|pola)\s*[:：]\s*(.+)$`)
)

type Translator interface {
	TranslateToIndonesian(ctx context.Context, korean string, englishHint string) (string, error)
}

type ImportBuildInput struct {
	BookSlug    string
	Title       string
	Kind        string
	Level       string
	OwnerID     string
	RightsBasis string
	Filename    string
	Raw         []byte
	OCR         OCRRunner
	Translator  Translator
}

func BuildBookFromUpload(
	ctx context.Context,
	input ImportBuildInput,
) (ParsedBook, ExtractionResult, error) {
	extraction, err := ExtractSource(ctx, input.Filename, input.Raw, input.OCR)
	if err != nil {
		return ParsedBook{}, ExtractionResult{}, err
	}

	var candidates []CandidateItem
	if extraction.Format == FormatCSV || extraction.Format == FormatTSV {
		candidates = classifyTableRows(extraction.TableRows)
	} else {
		chunks := ChunkByChapters(extraction.Text)
		candidates = classifyChunks(chunks)
	}

	candidates = enrichCandidates(ctx, candidates, input.Translator, extraction.UsedOCR)
	if len(candidates) == 0 {
		return ParsedBook{}, extraction, ErrNoExtractableItems
	}

	bookID := DeterministicUUID(input.BookSlug)
	items, counts, err := BuildValidatedItems(bookID, input.BookSlug, candidates)
	if err != nil {
		return ParsedBook{}, extraction, err
	}
	if len(items) == 0 {
		return ParsedBook{}, extraction, ErrNoExtractableItems
	}

	rightsBasis := strings.TrimSpace(input.RightsBasis)
	if rightsBasis == "" {
		rightsBasis = domain.RightsBasisPersonalUse
	}

	book := domain.ContentBook{
		ID:               bookID,
		Slug:             input.BookSlug,
		SourceChecksum:   extraction.SourceChecksum,
		Title:            NormalizeText(input.Title),
		Kind:             input.Kind,
		Level:            input.Level,
		Visibility:       domain.VisibilityPrivate,
		OwnerID:          input.OwnerID,
		RightsBasis:      rightsBasis,
		Version:          1,
		ItemCount:        counts.OKTotal,
		NeedsReviewCount: counts.NeedsReviewCount,
		PayloadBytes:     counts.PayloadBytes,
		UpdatedAt:        time.Now().UTC(),
	}

	report := BookReport{
		Slug:                  book.Slug,
		Title:                 book.Title,
		Kind:                  book.Kind,
		Level:                 book.Level,
		Visibility:            book.Visibility,
		SourceChecksum:        book.SourceChecksum,
		RawBytes:              extraction.StripStats.RawBytes,
		StrippedImageCount:    extraction.StripStats.StrippedImageCount,
		StrippedImageBytes:    extraction.StripStats.StrippedImageBytes,
		CleanTextBytes:        extraction.StripStats.CleanTextBytes,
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
	}, extraction, nil
}

func classifyTableRows(rows [][]string) []CandidateItem {
	candidates := make([]CandidateItem, 0, len(rows))
	for i, row := range rows {
		if len(row) < 2 {
			continue
		}
		korean := NormalizeText(row[0])
		meaning := NormalizeText(row[1])
		if i == 0 && isHeaderCell(korean) {
			continue
		}
		if korean == "" && meaning == "" {
			continue
		}
		pos := ""
		example := ""
		if len(row) >= 3 {
			pos = NormalizeText(row[2])
		}
		if len(row) >= 4 {
			example = NormalizeText(row[3])
		}
		candidates = append(candidates, CandidateItem{
			Chapter: "Bab 1",
			Type:    domain.ItemTypeVocabCard,
			Payload: VocabCardPayload{
				Korean:  korean,
				Meaning: meaning,
				POS:     pos,
				Example: example,
			},
		})
	}
	return candidates
}

func isHeaderCell(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return lower == "korean" || lower == "hangul" || lower == "word" || lower == "단어" || lower == "한국어"
}

func classifyChunks(chunks []ChapterChunk) []CandidateItem {
	var candidates []CandidateItem
	for _, chunk := range chunks {
		blocks := splitParagraphBlocks(chunk.Body)
		for _, block := range blocks {
			candidates = append(candidates, classifyBlock(chunk.Title, block)...)
		}
	}
	return candidates
}

func splitParagraphBlocks(body string) []string {
	rawBlocks := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n")
	blocks := make([]string, 0, len(rawBlocks))
	for _, raw := range rawBlocks {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			blocks = append(blocks, trimmed)
		}
	}
	return blocks
}

func classifyBlock(chapter string, block string) []CandidateItem {
	lines := nonEmptyLines(block)
	if len(lines) == 0 {
		return nil
	}

	if mcq, ok := tryParseMCQBlock(chapter, lines); ok {
		return []CandidateItem{mcq}
	}
	if grammar, ok := tryParseGrammarBlock(chapter, lines); ok {
		return []CandidateItem{grammar}
	}
	if vocabList := tryParseVocabLines(chapter, lines); len(vocabList) > 0 {
		return vocabList
	}

	body := NormalizeMultiline(block)
	if ContainsHangul(body) && utf8.RuneCountInString(body) >= minReadingBodyRunes {
		title := firstLineSummary(lines[0])
		return []CandidateItem{
			{
				Chapter: chapter,
				Type:    domain.ItemTypeReading,
				Payload: ReadingPayload{
					Title: title,
					Body:  body,
				},
			},
		}
	}
	return nil
}

func nonEmptyLines(block string) []string {
	raw := strings.Split(block, "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

func tryParseMCQBlock(chapter string, lines []string) (CandidateItem, bool) {
	var promptLines []string
	var choices []string
	answerIndex := -1

	for _, line := range lines {
		if match := mcqAnswerPattern.FindStringSubmatch(line); len(match) == 2 {
			answerIndex = parseMCQAnswerToken(match[1])
			continue
		}
		if match := mcqChoicePrefixPattern.FindStringSubmatch(line); len(match) == 3 {
			choices = append(choices, NormalizeText(match[2]))
			continue
		}
		if len(choices) == 0 {
			promptLines = append(promptLines, line)
		}
	}

	if len(choices) < 2 || len(promptLines) == 0 {
		return CandidateItem{}, false
	}

	return CandidateItem{
		Chapter: chapter,
		Type:    domain.ItemTypeMultipleChoice,
		Payload: MultipleChoicePayload{
			Prompt:      NormalizeText(strings.Join(promptLines, " ")),
			Choices:     choices,
			AnswerIndex: answerIndex,
		},
	}, true
}

func parseMCQAnswerToken(raw string) int {
	token := strings.TrimSpace(strings.ToUpper(raw))
	switch {
	case strings.HasPrefix(token, "①"), strings.HasPrefix(token, "1"), strings.HasPrefix(token, "A"):
		return 0
	case strings.HasPrefix(token, "②"), strings.HasPrefix(token, "2"), strings.HasPrefix(token, "B"):
		return 1
	case strings.HasPrefix(token, "③"), strings.HasPrefix(token, "3"), strings.HasPrefix(token, "C"):
		return 2
	case strings.HasPrefix(token, "④"), strings.HasPrefix(token, "4"), strings.HasPrefix(token, "D"):
		return 3
	default:
		return -1
	}
}

func tryParseGrammarBlock(chapter string, lines []string) (CandidateItem, bool) {
	first := lines[0]
	pattern := ""
	if match := grammarMarkerPattern.FindStringSubmatch(first); len(match) == 2 {
		pattern = NormalizeText(match[1])
	} else if (strings.Contains(first, "-아/어") || strings.Contains(first, "-(으)")) && ContainsHangul(first) {
		pattern = NormalizeText(strings.TrimLeft(first, "#*- "))
	}
	if pattern == "" {
		return CandidateItem{}, false
	}

	var explanationLines []string
	var examples []string
	for _, line := range lines[1:] {
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "•") {
			cleaned := strings.TrimSpace(strings.TrimLeft(line, "-*• "))
			if cleaned != "" {
				examples = append(examples, cleaned)
			}
			continue
		}
		explanationLines = append(explanationLines, line)
	}

	return CandidateItem{
		Chapter: chapter,
		Type:    domain.ItemTypeGrammar,
		Payload: GrammarPayload{
			Pattern:     pattern,
			Explanation: NormalizeMultiline(strings.Join(explanationLines, "\n")),
			Examples:    examples,
		},
	}, true
}

func tryParseVocabLines(chapter string, lines []string) []CandidateItem {
	var items []CandidateItem
	for _, line := range lines {
		if strings.HasPrefix(line, "|") && strings.Contains(line, "|") {
			if item, ok := parseMarkdownTableVocabLine(chapter, line); ok {
				items = append(items, item)
			}
			continue
		}
		if item, ok := parseDelimitedVocabLine(chapter, line); ok {
			items = append(items, item)
		}
	}
	return items
}

func parseMarkdownTableVocabLine(chapter string, line string) (CandidateItem, bool) {
	parts := strings.Split(strings.Trim(line, "| "), "|")
	if len(parts) < 2 {
		return CandidateItem{}, false
	}
	left := NormalizeText(parts[0])
	right := NormalizeText(parts[1])
	if left == "" || right == "" || strings.Contains(left, "---") || isHeaderCell(left) || !ContainsHangul(left) {
		return CandidateItem{}, false
	}
	pos := ""
	if len(parts) >= 3 {
		pos = NormalizeText(parts[2])
	}
	return CandidateItem{
		Chapter: chapter,
		Type:    domain.ItemTypeVocabCard,
		Payload: VocabCardPayload{
			Korean:  left,
			Meaning: right,
			POS:     pos,
		},
	}, true
}

func parseDelimitedVocabLine(chapter string, line string) (CandidateItem, bool) {
	cleaned := strings.TrimSpace(strings.TrimLeft(line, "-*• "))
	for _, sep := range []string{" - ", " — ", " : ", ": ", "\t"} {
		idx := strings.Index(cleaned, sep)
		if idx <= 0 {
			continue
		}
		left := NormalizeText(cleaned[:idx])
		right := NormalizeText(cleaned[idx+len(sep):])
		if left == "" || right == "" || !ContainsHangul(left) {
			continue
		}
		return CandidateItem{
			Chapter: chapter,
			Type:    domain.ItemTypeVocabCard,
			Payload: VocabCardPayload{
				Korean:  left,
				Meaning: right,
			},
		}, true
	}
	return CandidateItem{}, false
}

func firstLineSummary(line string) string {
	cleaned := NormalizeText(strings.TrimLeft(line, "#*- "))
	runes := []rune(cleaned)
	if len(runes) > 36 {
		return string(runes[:36])
	}
	return cleaned
}

func enrichCandidates(
	ctx context.Context,
	candidates []CandidateItem,
	translator Translator,
	usedOCR bool,
) []CandidateItem {
	enriched := make([]CandidateItem, 0, len(candidates))
	for _, candidate := range candidates {
		if vocab, ok := candidate.Payload.(VocabCardPayload); ok {
			if vocab.Romanization == "" && ContainsHangul(vocab.Korean) {
				vocab.Romanization = RomanizeKorean(vocab.Korean)
			}
			if translator != nil && vocab.MeaningID == "" && vocab.Korean != "" {
				if translated, err := translator.TranslateToIndonesian(ctx, vocab.Korean, vocab.Meaning); err == nil {
					cleaned := NormalizeText(translated)
					if cleaned != "" {
						vocab.MeaningID = cleaned
						vocab.Translation = "machine"
					}
				}
			}
			candidate.Payload = vocab
		}
		if usedOCR {
			candidate.NeedsReview = true
			if candidate.ReviewReason == "" {
				candidate.ReviewReason = "ocr_needs_review"
			}
		}
		enriched = append(enriched, candidate)
	}
	return enriched
}

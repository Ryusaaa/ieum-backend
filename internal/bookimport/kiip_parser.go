package bookimport

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

const (
	kiipSectionNone    = ""
	kiipSectionVocab   = "어휘"
	kiipSectionGrammar = "문법"
	kiipSectionReading = "읽기"
	kiipSectionCulture = "문화"
	kiipSectionListen  = "듣기"
	kiipSectionWriting = "쓰기"
)

var (
	kiipChapterNumPattern  = regexp.MustCompile(`^#\s+(\d{1,2})\s*$`)
	kiipNumberedPrompt     = regexp.MustCompile(`^(\d{1,2})\.\s+(.+)$`)
	kiipChoiceMarkers      = []string{"①", "②", "③", "④"}
	kiipCircledChapterNums = map[rune]int{
		'➊': 1, '➋': 2, '➌': 3, '➍': 4, '➎': 5,
		'➏': 6, '➐': 7, '➑': 8, '➒': 9, '➓': 10,
		'⓫': 11, '⓬': 12, '⓭': 13, '⓮': 14, '⓯': 15,
		'⓰': 16, '⓱': 17, '⓲': 18, '⓳': 19, '⓴': 20,
	}
	kiipAnswerKeyPattern = regexp.MustCompile(`^(\d{1,2})[.)]\s*([①②③④])\s*$`)
)

type kiipAnswerMap map[string]int

type kiipParserState struct {
	chapter        string
	section        string
	answers        kiipAnswerMap
	grammarPattern string
	grammarLines   []string
	readingTitle   string
	readingLines   []string
	mcqPrompt      string
	mcqNum         int
	mcqChoices     []string
	candidates     []CandidateItem
}

func ParseKIIP(cleanText string) []CandidateItem {
	bodyText, appendixText := splitKIIPAppendix(cleanText)
	state := &kiipParserState{
		answers: parseKIIPAnswerAppendix(appendixText),
	}

	for _, rawLine := range strings.Split(bodyText, "\n") {
		state.processLine(rawLine)
	}
	state.flushAll()
	return state.candidates
}

func splitKIIPAppendix(cleanText string) (string, string) {
	lines := strings.Split(cleanText, "\n")
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "#") &&
			(strings.Contains(trimmed, "정답") || strings.Contains(trimmed, "듣기 지문")) {
			return strings.Join(lines[:i], "\n"), strings.Join(lines[i:], "\n")
		}
	}
	return cleanText, ""
}

func parseKIIPAnswerAppendix(appendix string) kiipAnswerMap {
	answers := make(kiipAnswerMap)
	ambiguous := make(map[string]bool)
	chapter := ""

	for _, rawLine := range strings.Split(appendix, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if ch, ok := detectKIIPChapter(trimmed); ok {
			chapter = ch
			continue
		}
		if isContaminatedAnswerLine(trimmed) {
			continue
		}
		match := kiipAnswerKeyPattern.FindStringSubmatch(trimmed)
		if len(match) != 3 || chapter == "" {
			continue
		}
		key := chapter + ":" + match[1]
		idx := choiceMarkerIndex(match[2])
		if idx < 0 {
			continue
		}
		if existing, exists := answers[key]; exists && existing != idx {
			ambiguous[key] = true
			continue
		}
		answers[key] = idx
	}

	for key := range ambiguous {
		delete(answers, key)
	}
	return answers
}

func isContaminatedAnswerLine(line string) bool {
	return strings.Contains(line, ":") ||
		strings.Contains(line, "|") ||
		strings.Contains(line, "Track") ||
		strings.Contains(line, "가 ") ||
		strings.Contains(line, "나 ")
}

func (s *kiipParserState) processLine(rawLine string) {
	trimmed := cleanTableNoise(strings.TrimSpace(rawLine))
	if trimmed == "" || isIgnorableKIIPLine(trimmed) {
		return
	}

	if ch, ok := detectKIIPChapter(trimmed); ok {
		s.flushAll()
		s.chapter = ch
		s.section = kiipSectionNone
		return
	}

	if strings.HasPrefix(trimmed, "#") {
		s.handleHeading(trimmed)
		return
	}

	if s.tryHandleMultipleChoice(trimmed) {
		return
	}

	if s.grammarPattern != "" {
		s.appendGrammarLine(trimmed)
		return
	}

	if s.section == kiipSectionReading || s.section == kiipSectionCulture {
		s.appendReadingLine(trimmed)
	}
}

func (s *kiipParserState) handleHeading(line string) {
	s.flushMCQ()
	s.flushGrammar()

	headingText := strings.TrimSpace(strings.TrimLeft(line, "#"))
	if nextSection, ok := detectKIIPSection(headingText); ok {
		if nextSection != s.section {
			s.flushReading()
			s.section = nextSection
		}
		return
	}

	if s.section == kiipSectionGrammar && strings.HasPrefix(line, "###") {
		if isKIIPGrammarPatternHeading(headingText) {
			s.grammarPattern = headingText
		}
		return
	}

	if s.section == kiipSectionReading || s.section == kiipSectionCulture {
		if !isQuestionHeading(headingText) && ContainsHangul(headingText) && utf8.RuneCountInString(headingText) <= 40 {
			s.flushReading()
			s.readingTitle = headingText
		}
	}
}

func (s *kiipParserState) tryHandleMultipleChoice(line string) bool {
	if choiceText, ok := extractChoiceLine(line); ok {
		if s.mcqPrompt != "" {
			s.mcqChoices = append(s.mcqChoices, choiceText)
		}
		return true
	}

	if match := kiipNumberedPrompt.FindStringSubmatch(line); len(match) == 3 {
		if s.mcqPrompt != "" && len(s.mcqChoices) > 0 {
			s.flushMCQ()
		}
		num, err := strconv.Atoi(match[1])
		if err == nil && isLikelyMCQPrompt(match[2]) {
			s.flushGrammar()
			s.flushReading()
			s.mcqPrompt = strings.TrimSpace(match[2])
			s.mcqNum = num
			s.mcqChoices = nil
			return true
		}
	}

	if len(s.mcqChoices) > 0 {
		s.flushMCQ()
	}
	return false
}

func (s *kiipParserState) appendGrammarLine(line string) {
	if kiipNumberedPrompt.MatchString(line) || strings.HasPrefix(line, "보기") {
		s.flushGrammar()
		return
	}
	if !ContainsHangul(line) {
		return
	}
	s.grammarLines = append(s.grammarLines, line)
	if len(s.grammarLines) >= 6 {
		s.flushGrammar()
	}
}

func (s *kiipParserState) appendReadingLine(line string) {
	if strings.HasPrefix(line, "새단어") || strings.HasPrefix(line, "쓰기") || kiipNumberedPrompt.MatchString(line) {
		s.flushReading()
		return
	}
	if !ContainsHangul(line) || strings.Contains(line, "읽고 답해") || strings.Contains(line, "이야기해 보세요") {
		return
	}
	if s.readingTitle == "" && len(s.readingLines) == 0 && utf8.RuneCountInString(line) <= 25 && !strings.HasSuffix(line, ".") && !strings.HasSuffix(line, "다.") {
		s.readingTitle = line
		return
	}
	s.readingLines = append(s.readingLines, line)
}

func (s *kiipParserState) flushAll() {
	s.flushMCQ()
	s.flushGrammar()
	s.flushReading()
}

func (s *kiipParserState) flushGrammar() {
	if s.grammarPattern == "" || len(s.grammarLines) == 0 {
		s.grammarPattern = ""
		s.grammarLines = nil
		return
	}
	explanation := strings.Join(s.grammarLines, "\n")
	s.candidates = append(s.candidates, CandidateItem{
		Chapter: s.chapter,
		Type:    domain.ItemTypeGrammar,
		Payload: GrammarPayload{
			Pattern:     s.grammarPattern,
			Explanation: explanation,
		},
	})
	s.grammarPattern = ""
	s.grammarLines = nil
}

func (s *kiipParserState) flushReading() {
	if len(s.readingLines) == 0 {
		s.readingTitle = ""
		return
	}
	body := strings.Join(s.readingLines, "\n")
	if utf8.RuneCountInString(body) < minReadingBodyRunes {
		s.readingTitle = ""
		s.readingLines = nil
		return
	}
	title := s.readingTitle
	if title == "" {
		title = strings.TrimSpace(s.chapter + " " + s.section)
	}
	s.candidates = append(s.candidates, CandidateItem{
		Chapter: s.chapter,
		Type:    domain.ItemTypeReading,
		Payload: ReadingPayload{
			Title: title,
			Body:  body,
		},
	})
	s.readingTitle = ""
	s.readingLines = nil
}

func (s *kiipParserState) flushMCQ() {
	if s.mcqPrompt == "" || len(s.mcqChoices) == 0 {
		s.mcqPrompt = ""
		s.mcqNum = 0
		s.mcqChoices = nil
		return
	}

	answerIdx := -1
	needsReview := true
	reason := "missing_or_ambiguous_answer_key"

	key := s.chapter + ":" + strconv.Itoa(s.mcqNum)
	if idx, ok := s.answers[key]; ok && len(s.mcqChoices) == requiredChoiceCount {
		answerIdx = idx
		needsReview = false
		reason = ""
	} else if len(s.mcqChoices) != requiredChoiceCount {
		reason = "incomplete_choices"
	}

	s.candidates = append(s.candidates, CandidateItem{
		Chapter: s.chapter,
		Type:    domain.ItemTypeMultipleChoice,
		Payload: MultipleChoicePayload{
			Prompt:      s.mcqPrompt,
			Choices:     s.mcqChoices,
			AnswerIndex: answerIdx,
		},
		NeedsReview:  needsReview,
		ReviewReason: reason,
	})
	s.mcqPrompt = ""
	s.mcqNum = 0
	s.mcqChoices = nil
}

func detectKIIPChapter(line string) (string, bool) {
	if match := kiipChapterNumPattern.FindStringSubmatch(line); len(match) == 2 {
		return match[1] + "과", true
	}
	if strings.HasPrefix(line, "##") {
		for _, r := range line {
			if num, ok := kiipCircledChapterNums[r]; ok {
				return strconv.Itoa(num) + "과", true
			}
		}
	}
	return "", false
}

func detectKIIPSection(headingText string) (string, bool) {
	switch {
	case strings.Contains(headingText, "문법"):
		return kiipSectionGrammar, true
	case strings.Contains(headingText, "읽기"):
		return kiipSectionReading, true
	case strings.Contains(headingText, "한국 사회와 문화") || strings.Contains(headingText, "한국 문화"):
		return kiipSectionCulture, true
	case strings.Contains(headingText, "어휘"):
		return kiipSectionVocab, true
	case strings.Contains(headingText, "듣기") || strings.Contains(headingText, "말하기"):
		return kiipSectionListen, true
	case strings.Contains(headingText, "쓰기"):
		return kiipSectionWriting, true
	default:
		return "", false
	}
}

func isKIIPGrammarPatternHeading(headingText string) bool {
	if !ContainsHangul(headingText) {
		return false
	}
	if len(headingText) > 0 && headingText[0] >= '0' && headingText[0] <= '9' {
		return false
	}
	skipTokens := []string{"보기", "연습", "연 습", "발음", "대화", "문장", "질문"}
	for _, token := range skipTokens {
		if strings.Contains(headingText, token) {
			return false
		}
	}
	return true
}

func isQuestionHeading(headingText string) bool {
	return len(headingText) > 0 && headingText[0] >= '0' && headingText[0] <= '9'
}

func extractChoiceLine(line string) (string, bool) {
	for _, marker := range kiipChoiceMarkers {
		if strings.HasPrefix(line, marker) {
			return strings.TrimSpace(strings.TrimPrefix(line, marker)), true
		}
	}
	return "", false
}

func choiceMarkerIndex(marker string) int {
	for i, m := range kiipChoiceMarkers {
		if marker == m {
			return i
		}
	}
	return -1
}

func isLikelyMCQPrompt(text string) bool {
	return ContainsHangul(text) && (strings.Contains(text, "고르") ||
		strings.Contains(text, "맞는") ||
		strings.Contains(text, "다른") ||
		strings.Contains(text, "알맞") ||
		strings.Contains(text, "?"))
}

func cleanTableNoise(line string) string {
	if !strings.HasPrefix(line, "|") {
		return line
	}
	parts := strings.Split(line, "|")
	var kept []string
	for _, part := range parts {
		cell := strings.TrimSpace(part)
		if cell == "" || isTableSeparatorCell(cell) {
			continue
		}
		kept = append(kept, cell)
	}
	return strings.Join(kept, " ")
}

func isTableSeparatorCell(cell string) bool {
	trimmed := strings.Trim(cell, "-: ")
	return trimmed == ""
}

func isIgnorableKIIPLine(line string) bool {
	return line == "<div></div>" ||
		strings.HasPrefix(line, "[^") ||
		strings.HasPrefix(line, "---")
}

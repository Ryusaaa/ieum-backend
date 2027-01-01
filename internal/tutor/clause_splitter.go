package tutor

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const commaSplitMinRunes = 18

var feedbackLinePattern = regexp.MustCompile(`(?im)\n?(?:Feedback|Umpan balik|피드백)\s*:\s*(.+)$`)

type ClauseEvent struct {
	Seq  int    `json:"seq"`
	Text string `json:"text"`
	Lang string `json:"lang"`
}

type CorrectionEvent struct {
	Original      string `json:"original"`
	Corrected     string `json:"corrected"`
	ExplanationID string `json:"explanation_id"`
	Pattern       string `json:"pattern"`
	TopikLevel    int    `json:"topik_level"`
	ExampleKo     string `json:"example_ko"`
	ExampleID     string `json:"example_id"`
}

type ClauseAccumulator struct {
	fallbackLang string
	seq          int
	buf          strings.Builder
}

func NewClauseAccumulator(fallbackLang string) *ClauseAccumulator {
	lang := strings.ToLower(strings.TrimSpace(fallbackLang))
	if lang == "" {
		lang = "id"
	}
	return &ClauseAccumulator{fallbackLang: lang}
}

func (a *ClauseAccumulator) Push(token string) []ClauseEvent {
	var emitted []ClauseEvent
	for _, r := range token {
		a.buf.WriteRune(r)
		if isClauseDelimiter(r, utf8.RuneCountInString(a.buf.String())) {
			if ev, ok := a.flushCurrent(); ok {
				emitted = append(emitted, ev)
			}
		}
	}
	return emitted
}

func (a *ClauseAccumulator) Flush() []ClauseEvent {
	if ev, ok := a.flushCurrent(); ok {
		return []ClauseEvent{ev}
	}
	return nil
}

func (a *ClauseAccumulator) flushCurrent() (ClauseEvent, bool) {
	text := strings.TrimSpace(a.buf.String())
	a.buf.Reset()
	if text == "" {
		return ClauseEvent{}, false
	}
	a.seq++
	lang := a.fallbackLang
	if containsHangul(text) {
		lang = "ko"
	}
	return ClauseEvent{
		Seq:  a.seq,
		Text: text,
		Lang: lang,
	}, true
}

func isClauseDelimiter(r rune, bufferedRunes int) bool {
	switch r {
	case '.', '!', '?', '。', '！', '？', '\n':
		return true
	case ',':
		return bufferedRunes >= commaSplitMinRunes
	default:
		return false
	}
}

func ExtractStructuredCorrection(fullText string, userPrompt string, targetLevel int) *CorrectionEvent {
	match := feedbackLinePattern.FindStringSubmatch(fullText)
	if len(match) < 2 {
		return nil
	}
	explanation := strings.TrimSpace(match[1])
	if explanation == "" {
		return nil
	}
	level := targetLevel
	if level < 1 || level > 6 {
		level = 1
	}
	mainBody := strings.TrimSpace(fullText[:feedbackLinePattern.FindStringIndex(fullText)[0]])
	exampleKo := firstHangulLine(mainBody)
	return &CorrectionEvent{
		Original:      strings.TrimSpace(userPrompt),
		Corrected:     exampleKo,
		ExplanationID: explanation,
		Pattern:       "",
		TopikLevel:    level,
		ExampleKo:     exampleKo,
		ExampleID:     explanation,
	}
}

func firstHangulLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && containsHangul(trimmed) {
			return trimmed
		}
	}
	return ""
}

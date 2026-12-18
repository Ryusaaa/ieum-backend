package bookimport

import (
	"regexp"
	"strings"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

const maxByonExplanationLines = 6

var byonUnitPattern = regexp.MustCompile(`^#\s+UNIT\s+(\d+)\b`)

func ParseByonGrammar(cleanText string) []CandidateItem {
	var candidates []CandidateItem
	var currentUnit string
	var currentTitle string
	var bodyLines []string

	flush := func() {
		if currentUnit == "" {
			return
		}
		pattern := currentTitle
		if pattern == "" {
			pattern = currentUnit
		}
		explanation := strings.Join(bodyLines, "\n")
		candidates = append(candidates, CandidateItem{
			Chapter: currentUnit,
			Type:    domain.ItemTypeGrammar,
			Payload: GrammarPayload{
				Pattern:     pattern,
				Explanation: explanation,
			},
			NeedsReview:  !ContainsHangul(pattern) || !ContainsHangul(explanation),
			ReviewReason: byonReviewReason(pattern, explanation),
		})
		currentUnit = ""
		currentTitle = ""
		bodyLines = nil
	}

	for _, rawLine := range strings.Split(cleanText, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if match := byonUnitPattern.FindStringSubmatch(trimmed); len(match) == 2 {
			flush()
			currentUnit = "UNIT " + match[1]
			continue
		}
		if currentUnit == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") && strings.Contains(strings.ToUpper(trimmed), "KEY TO EXERCISES") {
			flush()
			break
		}
		if currentTitle == "" && strings.HasPrefix(trimmed, "## ") {
			currentTitle = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if len(bodyLines) < maxByonExplanationLines {
			bodyLines = append(bodyLines, trimmed)
		}
	}

	flush()
	return candidates
}

func byonReviewReason(pattern string, explanation string) string {
	if !ContainsHangul(pattern) || !ContainsHangul(explanation) {
		return "missing_hangul_glyphs"
	}
	return ""
}

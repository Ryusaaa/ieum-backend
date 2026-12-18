package bookimport

import (
	"strings"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

func ParseVocab1500(cleanText string) []CandidateItem {
	currentPOS := "명사"
	var candidates []CandidateItem

	for _, rawLine := range strings.Split(cleanText, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			if nextPOS, ok := detectPOSHeading(trimmed); ok {
				currentPOS = nextPOS
			}
			continue
		}
		lineItems := extractVocabPairsFromLine(trimmed, currentPOS)
		candidates = append(candidates, lineItems...)
	}

	return candidates
}

func detectPOSHeading(line string) (string, bool) {
	compact := strings.ReplaceAll(strings.TrimLeft(line, "#"), " ", "")
	switch compact {
	case "명사", "명":
		return "명사", true
	case "동사", "동":
		return "동사", true
	case "형용사", "형":
		return "형용사", true
	case "부사", "부":
		return "부사", true
	default:
		return "", false
	}
}

func extractVocabPairsFromLine(line string, pos string) []CandidateItem {
	tokens := strings.Fields(line)
	var koreanTokens []string
	var meaningTokens []string
	var items []CandidateItem

	flush := func() {
		if len(koreanTokens) == 0 || len(meaningTokens) == 0 {
			koreanTokens = nil
			meaningTokens = nil
			return
		}
		items = append(items, CandidateItem{
			Chapter: pos,
			Type:    domain.ItemTypeVocabCard,
			Payload: VocabCardPayload{
				Korean:  strings.Join(koreanTokens, " "),
				Meaning: strings.Join(meaningTokens, " "),
				POS:     pos,
			},
		})
		koreanTokens = nil
		meaningTokens = nil
	}

	for i, token := range tokens {
		if isDigitsOnly(token) {
			nextIsHangul := i+1 < len(tokens) && ContainsHangul(tokens[i+1])
			if len(meaningTokens) == 0 || nextIsHangul {
				continue
			}
		}
		if ContainsHangul(token) {
			if len(meaningTokens) > 0 {
				flush()
			}
			koreanTokens = append(koreanTokens, token)
			continue
		}
		if len(koreanTokens) > 0 {
			meaningTokens = append(meaningTokens, token)
		}
	}

	flush()
	return items
}

func isDigitsOnly(token string) bool {
	if token == "" {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

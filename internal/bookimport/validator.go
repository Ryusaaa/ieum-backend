package bookimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"golang.org/x/text/unicode/norm"
)

const (
	minReadingBodyRunes = 40
	requiredChoiceCount = 4
)

func ContainsHangul(text string) bool {
	for _, r := range text {
		if (r >= 0xAC00 && r <= 0xD7A3) || (r >= 0x3131 && r <= 0x318E) {
			return true
		}
	}
	return false
}

func ContainsImageResidue(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "data:image") ||
		strings.Contains(lower, "<img") ||
		strings.Contains(lower, "<image") ||
		strings.Contains(lower, "![")
}

func NormalizeText(text string) string {
	normalized := norm.NFC.String(text)
	return strings.Join(strings.Fields(normalized), " ")
}

func NormalizeMultiline(text string) string {
	normalized := norm.NFC.String(text)
	rawLines := strings.Split(normalized, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		cleaned := strings.Join(strings.Fields(raw), " ")
		if cleaned != "" {
			lines = append(lines, cleaned)
		}
	}
	return strings.Join(lines, "\n")
}

func DeterministicUUID(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf(
		"%08x-%04x-%04x-%04x-%012x",
		sum[0:4],
		sum[4:6],
		sum[6:8],
		sum[8:10],
		sum[10:16],
	)
}

func ContentHash(itemType string, payload []byte) string {
	sum := sha256.Sum256([]byte(itemType + ":" + string(payload)))
	return hex.EncodeToString(sum[:])
}

func ComputeItemKey(itemType string, chapter string, keyText string) string {
	raw := itemType + "|" + NormalizeText(chapter) + "|" + NormalizeText(keyText)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func candidateKeyText(candidate CandidateItem) string {
	switch payload := candidate.Payload.(type) {
	case VocabCardPayload:
		return payload.Korean
	case MultipleChoicePayload:
		return payload.Prompt
	case GrammarPayload:
		return payload.Pattern
	case ReadingPayload:
		return payload.Title
	default:
		return ""
	}
}

func BuildValidatedItems(
	bookID string,
	bookSlug string,
	candidates []CandidateItem,
) ([]domain.ContentItem, BookCounts, error) {
	counts := BookCounts{
		OKCountsByType: map[string]int{
			domain.ItemTypeVocabCard:      0,
			domain.ItemTypeMultipleChoice: 0,
			domain.ItemTypeGrammar:        0,
			domain.ItemTypeReading:        0,
		},
	}
	seenOKHashes := make(map[string]bool)
	seenItemKeys := make(map[string]int)
	items := make([]domain.ContentItem, 0, len(candidates))

	for _, candidate := range candidates {
		payloadBytes, status, err := validateCandidate(candidate)
		if err != nil {
			return nil, counts, err
		}
		hash := ContentHash(candidate.Type, payloadBytes)
		if status == domain.ItemStatusOK {
			if seenOKHashes[hash] {
				counts.DuplicateSkippedCount++
				continue
			}
			seenOKHashes[hash] = true
			counts.OKTotal++
			counts.OKCountsByType[candidate.Type]++
			counts.PayloadBytes += int64(len(payloadBytes))
		} else {
			counts.NeedsReviewCount++
		}

		position := len(items) + 1
		baseKey := ComputeItemKey(candidate.Type, candidate.Chapter, candidateKeyText(candidate))
		seenItemKeys[baseKey]++
		itemKey := baseKey
		if seenItemKeys[baseKey] > 1 {
			itemKey = fmt.Sprintf("%s#%d", baseKey, seenItemKeys[baseKey])
		}
		items = append(items, domain.ContentItem{
			ID:          DeterministicUUID(bookSlug + ":" + itemKey),
			BookID:      bookID,
			ItemKey:     itemKey,
			Chapter:     NormalizeText(candidate.Chapter),
			Position:    position,
			Type:        candidate.Type,
			Payload:     json.RawMessage(payloadBytes),
			ContentHash: hash,
			Status:      status,
			Version:     1,
		})
	}

	return items, counts, nil
}

func validateCandidate(candidate CandidateItem) ([]byte, string, error) {
	switch payload := candidate.Payload.(type) {
	case VocabCardPayload:
		return validateVocabPayload(payload, candidate.NeedsReview, candidate.ReviewReason)
	case MultipleChoicePayload:
		return validateMultipleChoicePayload(payload, candidate.NeedsReview, candidate.ReviewReason)
	case GrammarPayload:
		return validateGrammarPayload(payload, candidate.NeedsReview, candidate.ReviewReason)
	case ReadingPayload:
		return validateReadingPayload(payload, candidate.NeedsReview, candidate.ReviewReason)
	default:
		return nil, "", fmt.Errorf("unsupported payload type %T", candidate.Payload)
	}
}

func validateVocabPayload(
	payload VocabCardPayload,
	flagged bool,
	flagReason string,
) ([]byte, string, error) {
	payload.Korean = NormalizeText(payload.Korean)
	payload.Meaning = NormalizeText(payload.Meaning)
	payload.POS = NormalizeText(payload.POS)

	reason := firstNonEmpty(flagReason, payload.ReviewReason)
	if !flagged {
		switch {
		case !ContainsHangul(payload.Korean):
			reason = "missing_hangul"
		case payload.Meaning == "":
			reason = "missing_meaning"
		case ContainsImageResidue(payload.Korean) || ContainsImageResidue(payload.Meaning):
			reason = "image_residue"
		}
	}

	return finalizePayload(payload, reason, func(r string) any {
		payload.ReviewReason = r
		return payload
	})
}

func validateMultipleChoicePayload(
	payload MultipleChoicePayload,
	flagged bool,
	flagReason string,
) ([]byte, string, error) {
	payload.Prompt = NormalizeText(payload.Prompt)
	cleanedChoices := make([]string, 0, len(payload.Choices))
	for _, choice := range payload.Choices {
		cleanedChoices = append(cleanedChoices, NormalizeText(choice))
	}
	payload.Choices = cleanedChoices

	reason := firstNonEmpty(flagReason, payload.ReviewReason)
	if !flagged {
		reason = checkMultipleChoice(payload)
	}
	if reason != "" && (payload.AnswerIndex < 0 || payload.AnswerIndex >= requiredChoiceCount) {
		payload.AnswerIndex = -1
	}

	return finalizePayload(payload, reason, func(r string) any {
		payload.ReviewReason = r
		return payload
	})
}

func checkMultipleChoice(payload MultipleChoicePayload) string {
	if payload.Prompt == "" || !ContainsHangul(payload.Prompt) {
		return "invalid_prompt"
	}
	if len(payload.Choices) != requiredChoiceCount {
		return "incomplete_choices"
	}
	if !areChoicesUniqueAndNonEmpty(payload.Choices) {
		return "duplicate_or_empty_choices"
	}
	if payload.AnswerIndex < 0 || payload.AnswerIndex >= requiredChoiceCount {
		return "missing_or_invalid_answer_key"
	}
	if ContainsImageResidue(payload.Prompt) {
		return "image_residue"
	}
	for _, choice := range payload.Choices {
		if ContainsImageResidue(choice) {
			return "image_residue"
		}
	}
	return ""
}

func areChoicesUniqueAndNonEmpty(choices []string) bool {
	seen := make(map[string]bool, len(choices))
	for _, choice := range choices {
		if choice == "" || seen[choice] {
			return false
		}
		seen[choice] = true
	}
	return true
}

func validateGrammarPayload(
	payload GrammarPayload,
	flagged bool,
	flagReason string,
) ([]byte, string, error) {
	payload.Pattern = NormalizeText(payload.Pattern)
	payload.Explanation = NormalizeMultiline(payload.Explanation)
	cleanedExamples := make([]string, 0, len(payload.Examples))
	for _, ex := range payload.Examples {
		normalized := NormalizeText(ex)
		if normalized != "" {
			cleanedExamples = append(cleanedExamples, normalized)
		}
	}
	payload.Examples = cleanedExamples

	reason := firstNonEmpty(flagReason, payload.ReviewReason)
	if !flagged {
		switch {
		case !ContainsHangul(payload.Pattern):
			reason = "missing_hangul_pattern"
		case payload.Explanation == "":
			reason = "missing_explanation"
		case ContainsImageResidue(payload.Pattern) || ContainsImageResidue(payload.Explanation):
			reason = "image_residue"
		}
	}

	return finalizePayload(payload, reason, func(r string) any {
		payload.ReviewReason = r
		return payload
	})
}

func validateReadingPayload(
	payload ReadingPayload,
	flagged bool,
	flagReason string,
) ([]byte, string, error) {
	payload.Title = NormalizeText(payload.Title)
	payload.Body = NormalizeMultiline(payload.Body)

	reason := firstNonEmpty(flagReason, payload.ReviewReason)
	if !flagged {
		switch {
		case payload.Title == "":
			reason = "missing_title"
		case !ContainsHangul(payload.Body):
			reason = "missing_hangul_body"
		case utf8.RuneCountInString(payload.Body) < minReadingBodyRunes:
			reason = "body_too_short"
		case ContainsImageResidue(payload.Title) || ContainsImageResidue(payload.Body):
			reason = "image_residue"
		}
	}

	return finalizePayload(payload, reason, func(r string) any {
		payload.ReviewReason = r
		return payload
	})
}

func finalizePayload(
	cleanPayload any,
	reason string,
	withReason func(string) any,
) ([]byte, string, error) {
	status := domain.ItemStatusOK
	target := cleanPayload
	if reason != "" {
		status = domain.ItemStatusNeedsReview
		target = withReason(reason)
	}
	encoded, err := json.Marshal(target)
	if err != nil {
		return nil, "", err
	}
	if status == domain.ItemStatusOK && ContainsImageResidue(string(encoded)) {
		status = domain.ItemStatusNeedsReview
		encoded, err = json.Marshal(withReason("image_residue"))
		if err != nil {
			return nil, "", err
		}
	}
	return encoded, status, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

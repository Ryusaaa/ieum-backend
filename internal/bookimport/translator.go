package bookimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type VocabBatchEntry struct {
	ID      string `json:"id"`
	Korean  string `json:"korean"`
	Meaning string `json:"meaning"`
}

type TranslateReport struct {
	DryRun          bool              `json:"dry_run"`
	PendingCount    int               `json:"pending_count"`
	BatchCount      int               `json:"batch_count"`
	TranslatedCount int               `json:"translated_count"`
	SkippedCount    int               `json:"skipped_count"`
	PublicUpdated   int64             `json:"public_updated"`
	Samples         []VocabBatchEntry `json:"samples,omitempty"`
}

func BuildBatchTranslationPrompt(entries []VocabBatchEntry) string {
	payload, _ := json.Marshal(entries)
	return fmt.Sprintf(
		"Terjemahkan daftar kosakata Korea-Inggris berikut ke Bahasa Indonesia yang ringkas dan alami. Balas HANYA JSON object berformat {\"<id>\":\"<arti_indonesia>\"} tanpa markdown atau teks lain: %s",
		string(payload),
	)
}

func ParseBatchTranslationJSON(raw string) (map[string]string, error) {
	cleaned := strings.TrimSpace(raw)
	if start := strings.Index(cleaned, "{"); start >= 0 {
		if end := strings.LastIndex(cleaned, "}"); end > start {
			cleaned = cleaned[start : end+1]
		}
	}
	if cleaned == "" {
		return nil, errors.New("empty translation json")
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(parsed))
	for k, v := range parsed {
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key != "" && val != "" {
			out[key] = val
		}
	}
	return out, nil
}

func ApplyMachineTranslation(payload map[string]any, meaningID string) (map[string]any, bool) {
	trimmed := strings.TrimSpace(meaningID)
	if trimmed == "" || payload == nil {
		return payload, false
	}
	if existing, ok := payload["meaning_id"].(string); ok && strings.TrimSpace(existing) != "" {
		return payload, false
	}
	updated := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		updated[k] = v
	}
	updated["meaning_id"] = trimmed
	updated["translation"] = "machine"
	return updated, true
}

package bookimport

import (
	"strings"
	"testing"
)

func TestApplyMachineTranslationIsIdempotentAndBackwardCompatible(t *testing.T) {
	orig := map[string]any{
		"korean":  "가계부",
		"meaning": "household ledger",
		"pos":     "명사",
	}
	updated, changed := ApplyMachineTranslation(orig, "buku catatan keuangan")
	if !changed {
		t.Fatal("expected payload to be updated")
	}
	if updated["meaning"] != "household ledger" {
		t.Fatalf("original meaning must be preserved, got %v", updated["meaning"])
	}
	if updated["meaning_id"] != "buku catatan keuangan" {
		t.Fatalf("unexpected meaning_id: %v", updated["meaning_id"])
	}
	if updated["translation"] != "machine" {
		t.Fatalf("unexpected translation marker: %v", updated["translation"])
	}

	_, changedAgain := ApplyMachineTranslation(updated, "arti lain")
	if changedAgain {
		t.Fatal("second ApplyMachineTranslation call must be idempotent no-op")
	}
}

func TestParseBatchTranslationJSONExtractsObject(t *testing.T) {
	raw := "```json\n{\"id-1\": \"buku catatan\", \"id-2\": \"harga\"}\n```"
	parsed, err := ParseBatchTranslationJSON(raw)
	if err != nil {
		t.Fatalf("ParseBatchTranslationJSON error: %v", err)
	}
	if parsed["id-1"] != "buku catatan" || parsed["id-2"] != "harga" {
		t.Fatalf("unexpected parsed map: %v", parsed)
	}
}

func TestBuildBatchTranslationPromptContainsEntries(t *testing.T) {
	prompt := BuildBatchTranslationPrompt([]VocabBatchEntry{
		{ID: "1", Korean: "가계부", Meaning: "household ledger"},
	})
	if !strings.Contains(prompt, "가계부") || !strings.Contains(prompt, "household ledger") {
		t.Fatalf("unexpected prompt: %s", prompt)
	}
}

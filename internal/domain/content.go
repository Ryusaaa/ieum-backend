package domain

import (
	"encoding/json"
	"time"
)

const (
	VisibilityPrivate = "private"
	VisibilityPublic  = "public"

	BookKindVocab   = "kosakata"
	BookKindGrammar = "tata_bahasa"
	BookKindText    = "teks"

	BookLevelBasic        = "basic"
	BookLevelTopik1       = "topik1"
	BookLevelIntermediate = "intermediate"
	BookLevelTopik2       = "topik2"
	BookLevelMixed        = "mixed"

	ItemTypeVocabCard      = "kartu_kosakata"
	ItemTypeMultipleChoice = "soal_pilihan"
	ItemTypeGrammar        = "soal_tata_bahasa"
	ItemTypeReading        = "teks_bacaan"

	ItemStatusOK          = "ok"
	ItemStatusNeedsReview = "needs_review"
)

type ContentBook struct {
	ID               string    `json:"id"`
	Slug             string    `json:"slug"`
	SourceChecksum   string    `json:"source_checksum,omitempty"`
	Title            string    `json:"title"`
	Kind             string    `json:"kind"`
	Level            string    `json:"level"`
	Visibility       string    `json:"visibility"`
	Version          int       `json:"version"`
	ItemCount        int       `json:"item_count"`
	NeedsReviewCount int       `json:"needs_review_count,omitempty"`
	PayloadBytes     int64     `json:"payload_bytes"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type ContentItem struct {
	ID          string          `json:"id"`
	BookID      string          `json:"book_id,omitempty"`
	Chapter     string          `json:"chapter"`
	Position    int             `json:"position"`
	Type        string          `json:"type"`
	Payload     json.RawMessage `json:"payload"`
	ContentHash string          `json:"content_hash,omitempty"`
	Status      string          `json:"status,omitempty"`
	Version     int             `json:"version"`
}

type ContentItemsPage struct {
	BookSlug    string        `json:"book_slug"`
	BookVersion int           `json:"book_version"`
	Items       []ContentItem `json:"items"`
	NextAfter   int           `json:"next_after"`
	HasMore     bool          `json:"has_more"`
}

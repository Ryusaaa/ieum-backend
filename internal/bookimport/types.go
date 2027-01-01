package bookimport

import "github.com/Ryusaaa/ieum-backend/internal/domain"

type ParserKind string

const (
	ParserVocab1500   ParserKind = "vocab_1500"
	ParserKIIP        ParserKind = "kiip"
	ParserByonGrammar ParserKind = "byon_grammar"
	ParserImageOnly   ParserKind = "image_only"
)

type BookSpec struct {
	Filename   string
	Slug       string
	Title      string
	Kind       string
	Level      string
	ParserKind ParserKind
}

func KnownBookSpecs() []BookSpec {
	return []BookSpec{
		{
			Filename:   "1500-intermediate.md",
			Slug:       "vocab_1500_intermediate",
			Title:      "1500 Intermediate Korean Vocabulary",
			Kind:       domain.BookKindVocab,
			Level:      domain.BookLevelIntermediate,
			ParserKind: ParserVocab1500,
		},
		{
			Filename:   "한국어와 문화 중급1.md",
			Slug:       "kiip_korean_culture_mid1",
			Title:      "한국어와 문화 중급 1",
			Kind:       domain.BookKindText,
			Level:      domain.BookLevelIntermediate,
			ParserKind: ParserKIIP,
		},
		{
			Filename:   "한국어와 무화 중급2.md",
			Slug:       "kiip_korean_culture_mid2",
			Title:      "한국어와 문화 중급 2",
			Kind:       domain.BookKindText,
			Level:      domain.BookLevelIntermediate,
			ParserKind: ParserKIIP,
		},
		{
			Filename:   "basic-korean-grammar-and-workbook-by-andrew-byon.md",
			Slug:       "basic_korean_grammar_byon",
			Title:      "Basic Korean: A Grammar and Workbook",
			Kind:       domain.BookKindGrammar,
			Level:      domain.BookLevelBasic,
			ParserKind: ParserByonGrammar,
		},
		{
			Filename:   "30-days-intermediate-vocabulary.md",
			Slug:       "vocab_30_days_intermediate",
			Title:      "30 Days Intermediate Vocabulary",
			Kind:       domain.BookKindVocab,
			Level:      domain.BookLevelIntermediate,
			ParserKind: ParserImageOnly,
		},
		{
			Filename:   "쏙쏙 한국어 초급 TOPIK I Vocabulary 40 Days.md",
			Slug:       "vocab_soksok_topik1_40days",
			Title:      "쏙쏙 한국어 초급 TOPIK I Vocabulary 40 Days",
			Kind:       domain.BookKindVocab,
			Level:      domain.BookLevelTopik1,
			ParserKind: ParserImageOnly,
		},
	}
}

type StripStats struct {
	SourceChecksum     string `json:"source_checksum"`
	RawBytes           int64  `json:"raw_bytes"`
	StrippedImageCount int    `json:"stripped_image_count"`
	StrippedImageBytes int64  `json:"stripped_image_bytes"`
	CleanTextBytes     int64  `json:"clean_text_bytes"`
}

type VocabCardPayload struct {
	Korean       string `json:"korean"`
	Meaning      string `json:"meaning"`
	MeaningID    string `json:"meaning_id,omitempty"`
	Romanization string `json:"romanization,omitempty"`
	Example      string `json:"example,omitempty"`
	Translation  string `json:"translation,omitempty"`
	POS          string `json:"pos,omitempty"`
	ReviewReason string `json:"review_reason,omitempty"`
}

type MultipleChoicePayload struct {
	Prompt       string   `json:"prompt"`
	Choices      []string `json:"choices"`
	AnswerIndex  int      `json:"answer_index"`
	ReviewReason string   `json:"review_reason,omitempty"`
}

type GrammarPayload struct {
	Pattern      string   `json:"pattern"`
	Explanation  string   `json:"explanation"`
	Examples     []string `json:"examples,omitempty"`
	ReviewReason string   `json:"review_reason,omitempty"`
}

type ReadingPayload struct {
	Title        string `json:"title"`
	Body         string `json:"body"`
	ReviewReason string `json:"review_reason,omitempty"`
}

type CandidateItem struct {
	Chapter      string
	Type         string
	Payload      any
	NeedsReview  bool
	ReviewReason string
}

type BookCounts struct {
	OKCountsByType        map[string]int
	OKTotal               int
	NeedsReviewCount      int
	DuplicateSkippedCount int
	PayloadBytes          int64
}

type BookReport struct {
	Slug                  string         `json:"slug"`
	Title                 string         `json:"title"`
	Kind                  string         `json:"kind"`
	Level                 string         `json:"level"`
	Visibility            string         `json:"visibility"`
	SourceChecksum        string         `json:"source_checksum"`
	RawBytes              int64          `json:"raw_bytes"`
	StrippedImageCount    int            `json:"stripped_image_count"`
	StrippedImageBytes    int64          `json:"stripped_image_bytes"`
	CleanTextBytes        int64          `json:"clean_text_bytes"`
	OKCountsByType        map[string]int `json:"ok_counts_by_type"`
	OKTotal               int            `json:"ok_total"`
	NeedsReviewCount      int            `json:"needs_review_count"`
	DuplicateSkippedCount int            `json:"duplicate_skipped_count"`
	PayloadBytes          int64          `json:"payload_bytes"`
}

type ParsedBook struct {
	Book   domain.ContentBook
	Items  []domain.ContentItem
	Report BookReport
}

type ImportReport struct {
	Books                   []BookReport `json:"books"`
	TotalRawBytes           int64        `json:"total_raw_bytes"`
	TotalStrippedImageCount int          `json:"total_stripped_image_count"`
	TotalStrippedImageBytes int64        `json:"total_stripped_image_bytes"`
	TotalCleanTextBytes     int64        `json:"total_clean_text_bytes"`
	TotalOK                 int          `json:"total_ok"`
	TotalNeedsReview        int          `json:"total_needs_review"`
	TotalPayloadBytes       int64        `json:"total_payload_bytes"`
}

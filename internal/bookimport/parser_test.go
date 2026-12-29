package bookimport

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"golang.org/x/text/unicode/norm"
)

func TestStripStreamGiantBase64AndHTMLImages(t *testing.T) {
	giantPayload := strings.Repeat("QUJD", 60000)
	input := strings.Join([]string{
		"# 명 사",
		"![](data:image/jpeg;base64," + giantPayload + ")",
		"가계부 household ledger ![cover](https://example.com/a.png)",
		`<img src="photo.jpg" alt="test">`,
		"![][img1]",
		"[img1]: data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==",
		"교육 education",
	}, "\n")

	clean, stats, err := StripStream(strings.NewReader(input))
	if err != nil {
		t.Fatalf("StripStream failed: %v", err)
	}
	if stats.RawBytes != int64(len(input)) {
		t.Fatalf("expected raw_bytes=%d, got %d", len(input), stats.RawBytes)
	}
	if stats.StrippedImageCount != 5 {
		t.Fatalf("expected 5 stripped images, got %d", stats.StrippedImageCount)
	}
	if stats.StrippedImageBytes < 240000 {
		t.Fatalf("expected stripped_image_bytes >= 240000, got %d", stats.StrippedImageBytes)
	}
	if ContainsImageResidue(clean) {
		t.Fatalf("clean output still contains image residue: %q", clean)
	}
	if !strings.Contains(clean, "가계부 household ledger") || !strings.Contains(clean, "교육 education") {
		t.Fatalf("expected Hangul text preserved, got: %q", clean)
	}
	if len(stats.SourceChecksum) != 64 {
		t.Fatalf("expected 64-char sha256 checksum, got %q", stats.SourceChecksum)
	}
}

func TestStripStreamNormalizesUnicodeNFC(t *testing.T) {
	decomposed := norm.NFD.String("가계부 한국어")
	if decomposed == norm.NFC.String(decomposed) {
		t.Fatalf("expected NFD test input to differ from NFC")
	}

	clean, _, err := StripStream(strings.NewReader(decomposed + "\n"))
	if err != nil {
		t.Fatalf("StripStream failed: %v", err)
	}
	if !norm.NFC.IsNormalString(clean) {
		t.Fatalf("expected NFC normalized output")
	}
	if strings.TrimSpace(clean) != "가계부 한국어" {
		t.Fatalf("expected composed Hangul, got %q", clean)
	}
}

func TestParseVocab1500AndDeduplication(t *testing.T) {
	sample := strings.Join([]string{
		"1 가계부 household ledger 가난 poverty",
		"6 나들이 outing 8 만족 satisfaction",
		"# 명 사",
		"가계부 household ledger",
		"# 동 사",
		"가입하다 join 감동하다 be moved",
	}, "\n")

	spec := KnownBookSpecs()[0]
	parsed, err := ParseReader(spec, domain.VisibilityPrivate, strings.NewReader(sample))
	if err != nil {
		t.Fatalf("ParseReader failed: %v", err)
	}
	if parsed.Report.OKTotal != 6 {
		t.Fatalf("expected 6 unique ok vocab items, got %d", parsed.Report.OKTotal)
	}
	if parsed.Report.DuplicateSkippedCount != 1 {
		t.Fatalf("expected 1 duplicate skipped, got %d", parsed.Report.DuplicateSkippedCount)
	}
	if parsed.Book.ItemCount != 6 {
		t.Fatalf("expected book item_count=6, got %d", parsed.Book.ItemCount)
	}

	var last VocabCardPayload
	if err := json.Unmarshal(parsed.Items[len(parsed.Items)-1].Payload, &last); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if last.Korean != "감동하다" || last.Meaning != "be moved" || last.POS != "동사" {
		t.Fatalf("unexpected last vocab payload: %+v", last)
	}
}

func TestParseKIIPMultipleChoiceStrictAnswerVerification(t *testing.T) {
	sample := strings.Join([]string{
		"# 1",
		"## 듣기",
		"1. 대화의 내용과 맞는 것을 고르세요.",
		"① 에릭 씨는 한국 사람입니다.",
		"② 메이 씨는 외동딸입니다.",
		"③ 두 사람은 어제 처음 만났습니다.",
		"④ 에릭 씨는 형제가 없습니다.",
		"2. 신랑, 신부에 대한 것으로 맞는 것을 고르세요.",
		"① 첫 번째 보기입니다.",
		"② 두 번째 보기입니다.",
		"③ 세 번째 보기입니다.",
		"3. 알맞은 것을 고르세요.",
		"① 첫 번째입니다.",
		"② 두 번째입니다.",
		"③ 세 번째입니다.",
		"④ 네 번째입니다.",
		"# 정답",
		"# 1",
		"1. ②",
		"3. 메이 : 네, 그런데 ③",
	}, "\n")

	spec := KnownBookSpecs()[1]
	parsed, err := ParseReader(spec, domain.VisibilityPrivate, strings.NewReader(sample))
	if err != nil {
		t.Fatalf("ParseReader failed: %v", err)
	}
	if len(parsed.Items) != 3 {
		t.Fatalf("expected 3 mcq items, got %d", len(parsed.Items))
	}
	if parsed.Items[0].Status != domain.ItemStatusOK {
		t.Fatalf("expected item 0 status=ok, got %s", parsed.Items[0].Status)
	}
	var first MultipleChoicePayload
	if err := json.Unmarshal(parsed.Items[0].Payload, &first); err != nil {
		t.Fatalf("unmarshal first mcq: %v", err)
	}
	if first.AnswerIndex != 1 {
		t.Fatalf("expected verified answer_index=1, got %d", first.AnswerIndex)
	}
	if parsed.Items[1].Status != domain.ItemStatusNeedsReview {
		t.Fatalf("expected incomplete 3-choice item to be needs_review, got %s", parsed.Items[1].Status)
	}
	if parsed.Items[2].Status != domain.ItemStatusNeedsReview {
		t.Fatalf("expected contaminated-key item to be needs_review, got %s", parsed.Items[2].Status)
	}
	if parsed.Report.OKTotal != 1 || parsed.Report.NeedsReviewCount != 2 {
		t.Fatalf("expected 1 ok and 2 needs_review, got ok=%d needs_review=%d", parsed.Report.OKTotal, parsed.Report.NeedsReviewCount)
	}
}

func TestParseByonGrammarWithoutHangulMarksNeedsReview(t *testing.T) {
	sample := strings.Join([]string{
		"# UNIT 1",
		"## Reading Hangul (the Korean alphabet)",
		"However, there are vowel symbols that cannot be combined together.",
		"Example: G G (studies).",
		"# UNIT 2",
		"## Characteristics of the Korean language",
		"Korean is a subject-object-verb language.",
	}, "\n")

	spec := KnownBookSpecs()[3]
	parsed, err := ParseReader(spec, domain.VisibilityPrivate, strings.NewReader(sample))
	if err != nil {
		t.Fatalf("ParseReader failed: %v", err)
	}
	if parsed.Report.OKTotal != 0 {
		t.Fatalf("expected 0 ok items for book without Hangul, got %d", parsed.Report.OKTotal)
	}
	if parsed.Report.NeedsReviewCount != 2 {
		t.Fatalf("expected 2 needs_review units, got %d", parsed.Report.NeedsReviewCount)
	}
	if parsed.Report.PayloadBytes != 0 {
		t.Fatalf("expected 0 payload_bytes for ok items, got %d", parsed.Report.PayloadBytes)
	}
}

func TestParseReaderDeterministicIDs(t *testing.T) {
	sample := "# 명 사\n가계부 household ledger\n"
	spec := KnownBookSpecs()[0]

	first, err := ParseReader(spec, domain.VisibilityPrivate, strings.NewReader(sample))
	if err != nil {
		t.Fatalf("first ParseReader failed: %v", err)
	}
	second, err := ParseReader(spec, domain.VisibilityPrivate, strings.NewReader(sample))
	if err != nil {
		t.Fatalf("second ParseReader failed: %v", err)
	}
	if first.Book.ID != second.Book.ID {
		t.Fatalf("expected deterministic book ID, got %s vs %s", first.Book.ID, second.Book.ID)
	}
	if first.Items[0].ID != second.Items[0].ID || first.Items[0].ContentHash != second.Items[0].ContentHash {
		t.Fatalf("expected deterministic item ID and content hash")
	}
	if first.Items[0].ItemKey == "" {
		t.Fatalf("expected non-empty item_key")
	}

	updatedSample := "# 명 사\n가계부 family budget\n"
	updated, err := ParseReader(spec, domain.VisibilityPrivate, strings.NewReader(updatedSample))
	if err != nil {
		t.Fatalf("updated ParseReader failed: %v", err)
	}
	if updated.Items[0].ItemKey != first.Items[0].ItemKey {
		t.Fatalf("expected stable item_key across meaning edit, got %s vs %s", updated.Items[0].ItemKey, first.Items[0].ItemKey)
	}
}

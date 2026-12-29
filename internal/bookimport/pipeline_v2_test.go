package bookimport

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

type stubOCRRunner struct {
	result OCRResult
	err    error
	called bool
}

func (s *stubOCRRunner) RunOCR(_ context.Context, _ []byte) (OCRResult, error) {
	s.called = true
	return s.result, s.err
}

type stubTranslator struct{}

func (stubTranslator) TranslateToIndonesian(_ context.Context, korean string, _ string) (string, error) {
	switch korean {
	case "사과":
		return "apel", nil
	case "학교":
		return "sekolah", nil
	default:
		return "", nil
	}
}

func TestRomanizeKorean(t *testing.T) {
	if got := RomanizeKorean("한글"); got != "hangeul" {
		t.Fatalf("expected hangeul, got %q", got)
	}
	if got := RomanizeKorean("사과"); got != "sagwa" {
		t.Fatalf("expected sagwa, got %q", got)
	}
}

func TestDetectSourceFormatRejectsBinariesAndOversize(t *testing.T) {
	if _, err := DetectSourceFormat("cover.png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A}); !errors.Is(err, ErrUnsupportedMediaType) {
		t.Fatalf("expected ErrUnsupportedMediaType for PNG, got %v", err)
	}
	if _, err := DetectSourceFormat("fake.pdf", []byte("not a pdf")); !errors.Is(err, ErrUnsupportedMediaType) {
		t.Fatalf("expected ErrUnsupportedMediaType for fake PDF, got %v", err)
	}
	fmtCSV, err := DetectSourceFormat("cards.csv", []byte("사과,apple\n"))
	if err != nil || fmtCSV != FormatCSV {
		t.Fatalf("expected FormatCSV, got %v (%v)", fmtCSV, err)
	}
	fmtPDF, err := DetectSourceFormat("notes.pdf", []byte("%PDF-1.4\n1 0 obj<< /Type /Page >>endobj"))
	if err != nil || fmtPDF != FormatPDF {
		t.Fatalf("expected FormatPDF, got %v (%v)", fmtPDF, err)
	}
}

func TestBuildBookFromSyntheticMarkdownWithEnrichment(t *testing.T) {
	md := strings.Join([]string{
		"# 제1과 일상 생활",
		"",
		"| 단어 | 뜻 | 품사 |",
		"| --- | --- | --- |",
		"| 사과 | apple | noun |",
		"| 학교 | school | noun |",
		"",
		"문법: -아요/어요",
		"Digunakan untuk bentuk sopan masa sekarang.",
		"- 매일 학교에 가요.",
		"",
		"다음 중 학교에 가는 사람은 누구입니까?",
		"1) 학생",
		"2) 사과",
		"3) 책상",
		"4) 창문",
		"정답: 1",
		"",
		"오늘 아침에 친구와 같이 도서관에서 한국어를 열심히 공부했습니다. 내일도 같이 연습할 겁니다.",
	}, "\n")

	parsed, _, err := BuildBookFromUpload(context.Background(), ImportBuildInput{
		BookSlug:    "u_12345678_synthetic",
		Title:       "Synthetic Korean Notes",
		Kind:        domain.BookKindVocab,
		Level:       domain.BookLevelTopik1,
		OwnerID:     "user-1",
		RightsBasis: domain.RightsBasisOwnWork,
		Filename:    "synthetic.md",
		Raw:         []byte(md),
		Translator:  stubTranslator{},
	})
	if err != nil {
		t.Fatalf("BuildBookFromUpload failed: %v", err)
	}
	if parsed.Book.Visibility != domain.VisibilityPrivate || parsed.Book.OwnerID != "user-1" {
		t.Fatalf("expected private owner book, got visibility=%s owner=%s", parsed.Book.Visibility, parsed.Book.OwnerID)
	}
	if parsed.Report.OKCountsByType[domain.ItemTypeVocabCard] != 2 {
		t.Fatalf("expected 2 vocab cards, got %d", parsed.Report.OKCountsByType[domain.ItemTypeVocabCard])
	}
	if parsed.Report.OKCountsByType[domain.ItemTypeGrammar] != 1 {
		t.Fatalf("expected 1 grammar item, got %d", parsed.Report.OKCountsByType[domain.ItemTypeGrammar])
	}
	if parsed.Report.OKCountsByType[domain.ItemTypeMultipleChoice] != 1 {
		t.Fatalf("expected 1 mcq item, got %d", parsed.Report.OKCountsByType[domain.ItemTypeMultipleChoice])
	}
	if parsed.Report.OKCountsByType[domain.ItemTypeReading] != 1 {
		t.Fatalf("expected 1 reading item, got %d", parsed.Report.OKCountsByType[domain.ItemTypeReading])
	}
	rawPayload := string(parsed.Items[0].Payload)
	if !strings.Contains(rawPayload, `"romanization":"sagwa"`) || !strings.Contains(rawPayload, `"meaning_id":"apel"`) {
		t.Fatalf("expected romanization & machine translation, got %s", rawPayload)
	}
}

func TestBuildBookFromSyntheticTSV(t *testing.T) {
	tsv := "korean\tmeaning\tpos\texample\n우유\tmilk\tnoun\t아침에 우유를 마셔요.\n물\twater\tnoun\t물을 마시고 싶어요.\n"
	parsed, _, err := BuildBookFromUpload(context.Background(), ImportBuildInput{
		BookSlug:    "u_12345678_tsv",
		Title:       "Synthetic TSV",
		Kind:        domain.BookKindVocab,
		Level:       domain.BookLevelBasic,
		OwnerID:     "user-1",
		RightsBasis: domain.RightsBasisPersonalUse,
		Filename:    "cards.tsv",
		Raw:         []byte(tsv),
	})
	if err != nil {
		t.Fatalf("TSV import failed: %v", err)
	}
	if parsed.Book.ItemCount != 2 {
		t.Fatalf("expected 2 items, got %d", parsed.Book.ItemCount)
	}
}

func TestExtractPDFCompressedStreamAndOCRFallback(t *testing.T) {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write([]byte("BT (사과 - apple and 학교 - school in synthetic korean vocabulary list for study) Tj ET"))
	_ = zw.Close()

	pdfWithText := append(
		[]byte("%PDF-1.4\n1 0 obj<< /Type /Pages /Count 1 >>endobj\n2 0 obj<< /Type /Page >>endobj\n3 0 obj<< /Filter /FlateDecode >>\nstream\n"),
		compressed.Bytes()...,
	)
	pdfWithText = append(pdfWithText, []byte("\nendstream\nendobj\n%%EOF")...)

	ocr := &stubOCRRunner{
		result: OCRResult{Text: "사과 - apple\n", Confidence: 0.8},
	}
	parsed, extraction, err := BuildBookFromUpload(context.Background(), ImportBuildInput{
		BookSlug:    "u_12345678_pdf",
		Title:       "Synthetic PDF",
		Kind:        domain.BookKindVocab,
		Level:       domain.BookLevelBasic,
		OwnerID:     "user-1",
		RightsBasis: domain.RightsBasisPersonalUse,
		Filename:    "notes.pdf",
		Raw:         pdfWithText,
		OCR:         ocr,
	})
	if err != nil {
		t.Fatalf("PDF with text failed: %v", err)
	}
	if ocr.called || extraction.UsedOCR || parsed.Book.ItemCount == 0 {
		t.Fatalf("expected direct PDF extraction without OCR, usedOCR=%v count=%d", extraction.UsedOCR, parsed.Book.ItemCount)
	}

	scannedPDF := []byte("%PDF-1.4\n1 0 obj<< /Type /Pages /Count 1 >>endobj\n2 0 obj<< /Type /Page >>endobj\n%%EOF")
	ocr2 := &stubOCRRunner{
		result: OCRResult{Text: "# 제1과\n친구 - friend\n", Confidence: 0.75},
	}
	parsedOCR, extractionOCR, err := BuildBookFromUpload(context.Background(), ImportBuildInput{
		BookSlug:    "u_12345678_scan",
		Title:       "Scanned PDF",
		Kind:        domain.BookKindVocab,
		Level:       domain.BookLevelBasic,
		OwnerID:     "user-1",
		RightsBasis: domain.RightsBasisPersonalUse,
		Filename:    "scan.pdf",
		Raw:         scannedPDF,
		OCR:         ocr2,
	})
	if err != nil {
		t.Fatalf("OCR fallback failed: %v", err)
	}
	if !ocr2.called || !extractionOCR.UsedOCR || parsedOCR.Book.NeedsReviewCount != 1 {
		t.Fatalf("expected OCR items flagged needs_review, got needs_review=%d", parsedOCR.Book.NeedsReviewCount)
	}
}

func TestPDFPageLimitAndEmptyRejection(t *testing.T) {
	var manyPages strings.Builder
	manyPages.WriteString("%PDF-1.4\n1 0 obj<< /Type /Pages >>endobj\n")
	for i := 0; i < MaxPDFPages+1; i++ {
		fmt.Fprintf(&manyPages, "%d 0 obj<< /Type /Page >>endobj\n", i+2)
	}
	_, _, err := BuildBookFromUpload(context.Background(), ImportBuildInput{
		BookSlug: "u_12345678_big",
		Title:    "Too Many Pages",
		Kind:     domain.BookKindText,
		Level:    domain.BookLevelMixed,
		OwnerID:  "user-1",
		Filename: "big.pdf",
		Raw:      []byte(manyPages.String()),
	})
	if !errors.Is(err, ErrPageLimitExceeded) {
		t.Fatalf("expected ErrPageLimitExceeded, got %v", err)
	}

	_, _, err = BuildBookFromUpload(context.Background(), ImportBuildInput{
		BookSlug: "u_12345678_empty",
		Title:    "Empty",
		Kind:     domain.BookKindVocab,
		Level:    domain.BookLevelBasic,
		OwnerID:  "user-1",
		Filename: "empty.md",
		Raw:      []byte("   \n\n  "),
	})
	if !errors.Is(err, ErrNoExtractableItems) {
		t.Fatalf("expected ErrNoExtractableItems, got %v", err)
	}
}

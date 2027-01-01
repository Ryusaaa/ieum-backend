package httpapi

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

type memoryContentStore struct {
	books   map[string]domain.ContentBook
	items   map[string][]domain.ContentItem
	removed map[string][]string
}

func (m *memoryContentStore) ListAccessibleContentBooks(
	_ context.Context,
	userID string,
	includeAllPrivate bool,
) ([]domain.ContentBook, error) {
	result := make([]domain.ContentBook, 0, len(m.books))
	for _, book := range m.books {
		if !includeAllPrivate && book.Visibility != domain.VisibilityPublic && book.OwnerID != userID {
			continue
		}
		result = append(result, book)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Slug < result[j].Slug
	})
	return result, nil
}

func (m *memoryContentStore) GetContentBookBySlug(
	_ context.Context,
	slug string,
) (domain.ContentBook, error) {
	book, ok := m.books[slug]
	if !ok {
		return domain.ContentBook{}, repository.ErrNotFound
	}
	return book, nil
}

func (m *memoryContentStore) ListContentItemsPage(
	_ context.Context,
	bookID string,
	afterPosition int,
	limit int,
	sinceVersion int,
	itemType string,
	chapter string,
) ([]domain.ContentItem, bool, error) {
	source := m.items[bookID]
	matched := make([]domain.ContentItem, 0, len(source))
	for _, item := range source {
		if item.Position <= afterPosition {
			continue
		}
		if sinceVersion > 0 && item.Version <= sinceVersion {
			continue
		}
		if itemType != "" && item.Type != itemType {
			continue
		}
		if chapter != "" && item.Chapter != chapter {
			continue
		}
		matched = append(matched, item)
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].Position < matched[j].Position
	})
	hasMore := false
	if len(matched) > limit {
		hasMore = true
		matched = matched[:limit]
	}
	return matched, hasMore, nil
}

func (m *memoryContentStore) ListRemovedItemKeys(
	_ context.Context,
	bookID string,
	sinceVersion int,
) ([]string, error) {
	return m.removed[bookID], nil
}

func newContentTestFixture(rateLimitPerMin int) (http.Handler, string, string, string) {
	secret := "content-test-secret"
	allowedUserID := "11111111-1111-4111-8111-111111111111"
	regularUserID := "22222222-2222-4222-8222-222222222222"
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	store := &memoryContentStore{
		books: map[string]domain.ContentBook{
			"public_vocab": {
				ID:           "book-pub-1",
				Slug:         "public_vocab",
				Title:        "Public TOPIK Vocab",
				Kind:         domain.BookKindVocab,
				Level:        domain.BookLevelTopik1,
				Visibility:   domain.VisibilityPublic,
				Version:      2,
				ItemCount:    3,
				PayloadBytes: 300,
				UpdatedAt:    now,
			},
			"private_kiip": {
				ID:           "book-priv-1",
				Slug:         "private_kiip",
				Title:        "Private KIIP Culture",
				Kind:         domain.BookKindText,
				Level:        domain.BookLevelIntermediate,
				Visibility:   domain.VisibilityPrivate,
				Version:      1,
				ItemCount:    2,
				PayloadBytes: 240,
				UpdatedAt:    now,
			},
		},
		items: map[string][]domain.ContentItem{
			"book-pub-1": {
				{
					ID:       "pub-item-1",
					BookID:   "book-pub-1",
					Chapter:  "1과",
					Position: 1,
					Type:     domain.ItemTypeVocabCard,
					Payload:  json.RawMessage(`{"hangul":"가계부","meaning_en":"household ledger"}`),
					Status:   domain.ItemStatusOK,
					Version:  1,
				},
				{
					ID:       "pub-item-2",
					BookID:   "book-pub-1",
					Chapter:  "1과",
					Position: 2,
					Type:     domain.ItemTypeMultipleChoice,
					Payload:  json.RawMessage(`{"prompt_ko":"맞는 것을 고르세요.","options":["가","나"],"answer_index":0}`),
					Status:   domain.ItemStatusOK,
					Version:  1,
				},
				{
					ID:       "pub-item-review",
					BookID:   "book-pub-1",
					Chapter:  "1과",
					Position: 3,
					Type:     domain.ItemTypeGrammar,
					Payload:  json.RawMessage(`{"review_reason":"missing_answer_key"}`),
					Status:   domain.ItemStatusNeedsReview,
					Version:  2,
				},
				{
					ID:       "pub-item-4",
					BookID:   "book-pub-1",
					Chapter:  "2과",
					Position: 4,
					Type:     domain.ItemTypeReading,
					Payload:  json.RawMessage(`{"title_ko":"문화","body_ko":"한국 문화입니다."}`),
					Status:   domain.ItemStatusOK,
					Version:  2,
				},
			},
			"book-priv-1": {
				{
					ID:       "priv-item-1",
					BookID:   "book-priv-1",
					Chapter:  "1과",
					Position: 1,
					Type:     domain.ItemTypeVocabCard,
					Payload:  json.RawMessage(`{"hangul":"적응하다","meaning_en":"to adapt"}`),
					Status:   domain.ItemStatusOK,
					Version:  1,
				},
				{
					ID:       "priv-item-review",
					BookID:   "book-priv-1",
					Chapter:  "1과",
					Position: 2,
					Type:     domain.ItemTypeMultipleChoice,
					Payload:  json.RawMessage(`{"review_reason":"ambiguous_interleaved_key"}`),
					Status:   domain.ItemStatusNeedsReview,
					Version:  1,
				},
			},
		},
	}

	allowed := map[string]struct{}{allowedUserID: {}}
	handler := NewContentHandler(store, allowed, rateLimitPerMin)
	router := NewRouterWithDeps(RouterDeps{
		Pinger:         fakePinger{},
		ContentHandler: handler,
		JWTSecret:      secret,
	})
	allowedToken, _ := auth.SignAccessToken(allowedUserID, secret, 15*time.Minute, time.Now())
	regularToken, _ := auth.SignAccessToken(regularUserID, secret, 15*time.Minute, time.Now())
	return router, allowedToken, regularToken, secret
}

func TestContentAccessControlMatrix(t *testing.T) {
	router, allowedToken, regularToken, _ := newContentTestFixture(60)

	unauthReq := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
	unauthRec := httptest.NewRecorder()
	router.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without JWT, got %d", unauthRec.Code)
	}

	regBooksReq := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
	regBooksReq.Header.Set("Authorization", "Bearer "+regularToken)
	regBooksRec := httptest.NewRecorder()
	router.ServeHTTP(regBooksRec, regBooksReq)
	if regBooksRec.Code != http.StatusOK {
		t.Fatalf("regular list books = %d, body=%s", regBooksRec.Code, regBooksRec.Body.String())
	}
	var regCatalog struct {
		Books []domain.ContentBook `json:"books"`
	}
	if err := json.Unmarshal(regBooksRec.Body.Bytes(), &regCatalog); err != nil {
		t.Fatalf("decode regular catalog: %v", err)
	}
	if len(regCatalog.Books) != 1 || regCatalog.Books[0].Slug != "public_vocab" {
		t.Fatalf("regular user must see only public books, got %+v", regCatalog.Books)
	}

	allowedPrivReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/private_kiip/items", nil)
	allowedPrivReq.Header.Set("Authorization", "Bearer "+allowedToken)
	allowedPrivRec := httptest.NewRecorder()
	router.ServeHTTP(allowedPrivRec, allowedPrivReq)
	if allowedPrivRec.Code != http.StatusOK {
		t.Fatalf("allowed user private items = %d, body=%s", allowedPrivRec.Code, allowedPrivRec.Body.String())
	}
	privateETag := allowedPrivRec.Header().Get("ETag")
	if privateETag == "" {
		t.Fatal("expected ETag header for private book items")
	}

	regPrivWithETagReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/private_kiip/items", nil)
	regPrivWithETagReq.Header.Set("Authorization", "Bearer "+regularToken)
	regPrivWithETagReq.Header.Set("If-None-Match", privateETag)
	regPrivWithETagRec := httptest.NewRecorder()
	router.ServeHTTP(regPrivWithETagRec, regPrivWithETagReq)
	if regPrivWithETagRec.Code != http.StatusForbidden {
		t.Fatalf("regular user with valid If-None-Match on private book must get 403, got %d", regPrivWithETagRec.Code)
	}

	regPrivDetailReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/private_kiip", nil)
	regPrivDetailReq.Header.Set("Authorization", "Bearer "+regularToken)
	regPrivDetailRec := httptest.NewRecorder()
	router.ServeHTTP(regPrivDetailRec, regPrivDetailReq)
	if regPrivDetailRec.Code != http.StatusForbidden {
		t.Fatalf("regular user private book detail must get 403, got %d", regPrivDetailRec.Code)
	}

	regPubReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/public_vocab/items", nil)
	regPubReq.Header.Set("Authorization", "Bearer "+regularToken)
	regPubRec := httptest.NewRecorder()
	router.ServeHTTP(regPubRec, regPubReq)
	if regPubRec.Code != http.StatusOK {
		t.Fatalf("regular user public book items = %d", regPubRec.Code)
	}

	missingReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/does_not_exist/items", nil)
	missingReq.Header.Set("Authorization", "Bearer "+allowedToken)
	missingRec := httptest.NewRecorder()
	router.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing book expected 404, got %d", missingRec.Code)
	}
}

func TestContentNeedsReviewFilteredAndPagination(t *testing.T) {
	router, _, regularToken, _ := newContentTestFixture(60)

	page1Req := httptest.NewRequest(http.MethodGet, "/v1/content/books/public_vocab/items?after=0&limit=2", nil)
	page1Req.Header.Set("Authorization", "Bearer "+regularToken)
	page1Rec := httptest.NewRecorder()
	router.ServeHTTP(page1Rec, page1Req)
	if page1Rec.Code != http.StatusOK {
		t.Fatalf("page 1 status = %d, body=%s", page1Rec.Code, page1Rec.Body.String())
	}
	var page1 domain.ContentItemsPage
	if err := json.Unmarshal(page1Rec.Body.Bytes(), &page1); err != nil {
		t.Fatalf("decode page 1: %v", err)
	}
	if !page1.HasMore || page1.NextAfter != 2 || len(page1.Items) != 2 {
		t.Fatalf("unexpected page 1: %+v", page1)
	}

	page2Req := httptest.NewRequest(http.MethodGet, "/v1/content/books/public_vocab/items?after=2&limit=5", nil)
	page2Req.Header.Set("Authorization", "Bearer "+regularToken)
	page2Rec := httptest.NewRecorder()
	router.ServeHTTP(page2Rec, page2Req)
	if page2Rec.Code != http.StatusOK {
		t.Fatalf("page 2 status = %d", page2Rec.Code)
	}
	var page2 domain.ContentItemsPage
	if err := json.Unmarshal(page2Rec.Body.Bytes(), &page2); err != nil {
		t.Fatalf("decode page 2: %v", err)
	}
	if page2.HasMore || len(page2.Items) != 1 || page2.Items[0].Position != 4 || page2.NextAfter != 4 {
		t.Fatalf("needs_review item must be excluded on page 2, got %+v", page2)
	}

	diffReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/public_vocab/items?since_version=1", nil)
	diffReq.Header.Set("Authorization", "Bearer "+regularToken)
	diffRec := httptest.NewRecorder()
	router.ServeHTTP(diffRec, diffReq)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("since_version status = %d", diffRec.Code)
	}
	var diffPage domain.ContentItemsPage
	if err := json.Unmarshal(diffRec.Body.Bytes(), &diffPage); err != nil {
		t.Fatalf("decode diff page: %v", err)
	}
	if len(diffPage.Items) != 1 || diffPage.Items[0].ID != "pub-item-4" {
		t.Fatalf("expected only v2 ok item for since_version=1, got %+v", diffPage.Items)
	}

	badReq := httptest.NewRequest(http.MethodGet, "/v1/content/books/public_vocab/items?after=-1", nil)
	badReq.Header.Set("Authorization", "Bearer "+regularToken)
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative after, got %d", badRec.Code)
	}
}

func TestContentETagNotModifiedAndGzip(t *testing.T) {
	router, allowedToken, _, _ := newContentTestFixture(60)

	req1 := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
	req1.Header.Set("Authorization", "Bearer "+allowedToken)
	req1.Header.Set("Accept-Encoding", "gzip")
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("gzip books status = %d", rec1.Code)
	}
	if rec1.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip, got %q", rec1.Header().Get("Content-Encoding"))
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected non-empty ETag")
	}

	gzReader, err := gzip.NewReader(rec1.Body)
	if err != nil {
		t.Fatalf("open gzip reader: %v", err)
	}
	rawBody, err := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if err != nil {
		t.Fatalf("decompress gzip body: %v", err)
	}
	var catalog struct {
		Books []domain.ContentBook `json:"books"`
	}
	if err := json.Unmarshal(rawBody, &catalog); err != nil {
		t.Fatalf("unmarshal decompressed json: %v", err)
	}
	if len(catalog.Books) != 2 {
		t.Fatalf("allowed user expected 2 books, got %d", len(catalog.Books))
	}

	req304 := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
	req304.Header.Set("Authorization", "Bearer "+allowedToken)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	router.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Fatalf("expected empty body for 304, got %d bytes", rec304.Body.Len())
	}
}

func TestContentRateLimitEnforcement(t *testing.T) {
	router, _, regularToken, _ := newContentTestFixture(3)

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	tooManyCount := 0

	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
			req.Header.Set("Authorization", "Bearer "+regularToken)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			case http.StatusOK:
				okCount++
			case http.StatusTooManyRequests:
				tooManyCount++
			}
		}()
	}
	wg.Wait()

	if okCount != 3 || tooManyCount != 3 {
		t.Fatalf("expected 3 OK and 3 429 responses, got ok=%d 429=%d", okCount, tooManyCount)
	}
}

func TestContentPrivateOwnerScopingAndRemovedTombstones(t *testing.T) {
	secret := "owner-test-secret"
	ownerID := "33333333-3333-4333-8333-333333333333"
	otherID := "44444444-4444-4444-8444-444444444444"
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	store := &memoryContentStore{
		books: map[string]domain.ContentBook{
			"owner_private": {
				ID:          "book-owner-1",
				Slug:        "owner_private",
				Title:       "Owner Private Book",
				Kind:        domain.BookKindVocab,
				Level:       domain.BookLevelBasic,
				Visibility:  domain.VisibilityPrivate,
				OwnerID:     ownerID,
				RightsBasis: domain.RightsBasisPersonalUse,
				Version:     2,
				ItemCount:   1,
				UpdatedAt:   now,
			},
		},
		items: map[string][]domain.ContentItem{
			"book-owner-1": {
				{
					ID:       "item-1",
					BookID:   "book-owner-1",
					ItemKey:  "key-1",
					Chapter:  "1과",
					Position: 1,
					Type:     domain.ItemTypeVocabCard,
					Payload:  json.RawMessage(`{"korean":"학교","meaning":"school"}`),
					Status:   domain.ItemStatusOK,
					Version:  2,
				},
			},
		},
		removed: map[string][]string{
			"book-owner-1": {"key-deleted"},
		},
	}

	router := NewRouterWithDeps(RouterDeps{
		ContentHandler: NewContentHandler(store, nil, 60),
		JWTSecret:      secret,
	})
	ownerToken, _ := auth.SignAccessToken(ownerID, secret, 15*time.Minute, time.Now())
	otherToken, _ := auth.SignAccessToken(otherID, secret, 15*time.Minute, time.Now())

	reqOther := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
	reqOther.Header.Set("Authorization", "Bearer "+otherToken)
	recOther := httptest.NewRecorder()
	router.ServeHTTP(recOther, reqOther)
	var otherCatalog struct {
		Books []domain.ContentBook `json:"books"`
	}
	_ = json.Unmarshal(recOther.Body.Bytes(), &otherCatalog)
	if len(otherCatalog.Books) != 0 {
		t.Fatalf("other user must not see owner's private book, got %+v", otherCatalog.Books)
	}

	reqOtherBook := httptest.NewRequest(http.MethodGet, "/v1/content/books/owner_private", nil)
	reqOtherBook.Header.Set("Authorization", "Bearer "+otherToken)
	recOtherBook := httptest.NewRecorder()
	router.ServeHTTP(recOtherBook, reqOtherBook)
	if recOtherBook.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner on private book, got %d", recOtherBook.Code)
	}

	reqOwner := httptest.NewRequest(http.MethodGet, "/v1/content/books", nil)
	reqOwner.Header.Set("Authorization", "Bearer "+ownerToken)
	recOwner := httptest.NewRecorder()
	router.ServeHTTP(recOwner, reqOwner)
	var ownerCatalog struct {
		Books []domain.ContentBook `json:"books"`
	}
	_ = json.Unmarshal(recOwner.Body.Bytes(), &ownerCatalog)
	if len(ownerCatalog.Books) != 1 || ownerCatalog.Books[0].Slug != "owner_private" {
		t.Fatalf("owner expected 1 private book, got %+v", ownerCatalog.Books)
	}

	reqItems := httptest.NewRequest(http.MethodGet, "/v1/content/books/owner_private/items?since_version=1", nil)
	reqItems.Header.Set("Authorization", "Bearer "+ownerToken)
	recItems := httptest.NewRecorder()
	router.ServeHTTP(recItems, reqItems)
	if recItems.Code != http.StatusOK {
		t.Fatalf("owner diff items status = %d", recItems.Code)
	}
	var page domain.ContentItemsPage
	_ = json.Unmarshal(recItems.Body.Bytes(), &page)
	if len(page.Items) != 1 || page.Items[0].ItemKey != "key-1" {
		t.Fatalf("expected item_key=key-1, got %+v", page.Items)
	}
	if len(page.Removed) != 1 || page.Removed[0] != "key-deleted" {
		t.Fatalf("expected removed=[key-deleted], got %+v", page.Removed)
	}
}

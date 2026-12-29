package httpapi

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/go-chi/chi/v5"
)

const (
	defaultContentPageLimit       = 50
	minContentPageLimit           = 1
	maxContentPageLimit           = 200
	defaultContentRateLimitPerMin = 60
	contentRateWindow             = time.Minute
	contentRateEvictIdle          = 15 * time.Minute
	contentCacheControlHeader     = "private, no-cache"
	contentVaryHeader             = "Accept-Encoding, Authorization"
	contentRetryAfterHeader       = "1"
)

type ContentStore interface {
	ListAccessibleContentBooks(ctx context.Context, userID string, includeAllPrivate bool) ([]domain.ContentBook, error)
	GetContentBookBySlug(ctx context.Context, slug string) (domain.ContentBook, error)
	ListContentItemsPage(
		ctx context.Context,
		bookID string,
		afterPosition int,
		limit int,
		sinceVersion int,
		itemType string,
		chapter string,
	) ([]domain.ContentItem, bool, error)
	ListRemovedItemKeys(ctx context.Context, bookID string, sinceVersion int) ([]string, error)
}

type contentItemsQuery struct {
	after        int
	limit        int
	sinceVersion int
	itemType     string
	chapter      string
}

type userTokenBucket struct {
	tokens     float64
	lastRefill time.Time
}

type contentRateLimiter struct {
	mu           sync.Mutex
	capacity     float64
	refillPerSec float64
	buckets      map[string]*userTokenBucket
	now          func() time.Time
	lastEvict    time.Time
}

func newContentRateLimiter(limitPerMin int, nowFn func() time.Time) *contentRateLimiter {
	if limitPerMin <= 0 {
		limitPerMin = defaultContentRateLimitPerMin
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &contentRateLimiter{
		capacity:     float64(limitPerMin),
		refillPerSec: float64(limitPerMin) / contentRateWindow.Seconds(),
		buckets:      make(map[string]*userTokenBucket),
		now:          nowFn,
		lastEvict:    nowFn(),
	}
}

func (l *contentRateLimiter) Allow(userID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if now.Sub(l.lastEvict) >= contentRateEvictIdle {
		for id, bucket := range l.buckets {
			if now.Sub(bucket.lastRefill) >= contentRateEvictIdle {
				delete(l.buckets, id)
			}
		}
		l.lastEvict = now
	}

	bucket, exists := l.buckets[userID]
	if !exists {
		l.buckets[userID] = &userTokenBucket{
			tokens:     l.capacity - 1,
			lastRefill: now,
		}
		return true
	}

	elapsed := now.Sub(bucket.lastRefill).Seconds()
	if elapsed > 0 {
		bucket.tokens += elapsed * l.refillPerSec
		if bucket.tokens > l.capacity {
			bucket.tokens = l.capacity
		}
		bucket.lastRefill = now
	}
	if bucket.tokens < 1 {
		return false
	}
	bucket.tokens -= 1
	return true
}

type ContentHandler struct {
	store          ContentStore
	allowedUserIDs map[string]struct{}
	limiter        *contentRateLimiter
}

func NewContentHandler(
	store ContentStore,
	allowedUserIDs map[string]struct{},
	rateLimitPerMin int,
) *ContentHandler {
	copied := make(map[string]struct{}, len(allowedUserIDs))
	for id := range allowedUserIDs {
		copied[id] = struct{}{}
	}
	return &ContentHandler{
		store:          store,
		allowedUserIDs: copied,
		limiter:        newContentRateLimiter(rateLimitPerMin, time.Now),
	}
}

func (h *ContentHandler) isAllowed(userID string) bool {
	_, ok := h.allowedUserIDs[userID]
	return ok
}

func (h *ContentHandler) enforceRateLimit(w http.ResponseWriter, userID string) bool {
	if h.limiter.Allow(userID) {
		return true
	}
	w.Header().Set("Retry-After", contentRetryAfterHeader)
	writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
	return false
}

func (h *ContentHandler) ListBooks(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	includePrivate := h.isAllowed(userID)
	books, err := h.store.ListAccessibleContentBooks(r.Context(), userID, includePrivate)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load content books")
		return
	}
	if books == nil {
		books = make([]domain.ContentBook, 0)
	}

	etag := buildBooksCatalogETag(userID, includePrivate, books)
	setContentCacheHeaders(w, etag)
	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeContentJSON(w, r, http.StatusOK, map[string]any{"books": books})
}

func (h *ContentHandler) GetBook(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	book, ok := h.loadAuthorizedBook(w, r, userID)
	if !ok {
		return
	}

	etag := buildSingleBookETag(book)
	setContentCacheHeaders(w, etag)
	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeContentJSON(w, r, http.StatusOK, book)
}

func (h *ContentHandler) ListBookItems(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	query, err := parseContentItemsQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	book, ok := h.loadAuthorizedBook(w, r, userID)
	if !ok {
		return
	}

	etag := buildBookItemsETag(book.Slug, book.Version, query)
	setContentCacheHeaders(w, etag)
	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	items, hasMore, err := h.store.ListContentItemsPage(
		r.Context(),
		book.ID,
		query.after,
		query.limit,
		query.sinceVersion,
		query.itemType,
		query.chapter,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load content items")
		return
	}
	safeItems := filterOKContentItems(items)
	nextAfter := query.after
	if len(safeItems) > 0 {
		nextAfter = safeItems[len(safeItems)-1].Position
	}
	var removed []string
	if query.sinceVersion > 0 && query.after == 0 {
		removed, err = h.store.ListRemovedItemKeys(r.Context(), book.ID, query.sinceVersion)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load removed items")
			return
		}
	}
	page := domain.ContentItemsPage{
		BookSlug:    book.Slug,
		BookVersion: book.Version,
		Items:       safeItems,
		Removed:     removed,
		NextAfter:   nextAfter,
		HasMore:     hasMore,
	}
	writeContentJSON(w, r, http.StatusOK, page)
}

func (h *ContentHandler) loadAuthorizedBook(
	w http.ResponseWriter,
	r *http.Request,
	userID string,
) (domain.ContentBook, bool) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	book, err := h.store.GetContentBookBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "content book not found")
			return domain.ContentBook{}, false
		}
		writeError(w, http.StatusInternalServerError, "failed to load content book")
		return domain.ContentBook{}, false
	}
	if book.Visibility != domain.VisibilityPublic && book.OwnerID != userID && !h.isAllowed(userID) {
		writeError(w, http.StatusForbidden, "forbidden: private book access denied")
		return domain.ContentBook{}, false
	}
	return book, true
}

func parseContentItemsQuery(r *http.Request) (contentItemsQuery, error) {
	values := r.URL.Query()
	after, err := parseNonNegativeIntParam(values.Get("after"), 0, "after")
	if err != nil {
		return contentItemsQuery{}, err
	}
	sinceVersion, err := parseNonNegativeIntParam(values.Get("since_version"), 0, "since_version")
	if err != nil {
		return contentItemsQuery{}, err
	}
	limit, err := parseClampedLimitParam(values.Get("limit"))
	if err != nil {
		return contentItemsQuery{}, err
	}
	return contentItemsQuery{
		after:        after,
		limit:        limit,
		sinceVersion: sinceVersion,
		itemType:     strings.TrimSpace(values.Get("type")),
		chapter:      strings.TrimSpace(values.Get("chapter")),
	}, nil
}

func parseNonNegativeIntParam(raw string, fallback int, name string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	val, err := strconv.Atoi(trimmed)
	if err != nil || val < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return val, nil
}

func parseClampedLimitParam(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultContentPageLimit, nil
	}
	val, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, errors.New("limit must be an integer")
	}
	if val < minContentPageLimit {
		return minContentPageLimit, nil
	}
	if val > maxContentPageLimit {
		return maxContentPageLimit, nil
	}
	return val, nil
}

func filterOKContentItems(items []domain.ContentItem) []domain.ContentItem {
	filtered := make([]domain.ContentItem, 0, len(items))
	for _, item := range items {
		if item.Status != "" && item.Status != domain.ItemStatusOK {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func setContentCacheHeaders(w http.ResponseWriter, etag string) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", contentCacheControlHeader)
	w.Header().Set("Vary", contentVaryHeader)
}

func buildBooksCatalogETag(userID string, includePrivate bool, books []domain.ContentBook) string {
	var b strings.Builder
	fmt.Fprintf(&b, "catalog:%s:%t", userID, includePrivate)
	for _, book := range books {
		fmt.Fprintf(&b, "|%s:%d:%d:%d", book.Slug, book.Version, book.ItemCount, book.UpdatedAt.UnixNano())
	}
	return formatStrongETag("books", b.String())
}

func buildSingleBookETag(book domain.ContentBook) string {
	raw := fmt.Sprintf("%s:%d:%d:%d", book.Slug, book.Version, book.ItemCount, book.UpdatedAt.UnixNano())
	return formatStrongETag("book", raw)
}

func buildBookItemsETag(slug string, version int, query contentItemsQuery) string {
	raw := fmt.Sprintf(
		"%s:%d:%d:%d:%d:%s:%s",
		slug,
		version,
		query.after,
		query.limit,
		query.sinceVersion,
		query.itemType,
		query.chapter,
	)
	return formatStrongETag("items", raw)
}

func formatStrongETag(prefix string, raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return fmt.Sprintf(`"%s-%s"`, prefix, hex.EncodeToString(sum[:8]))
}

func ifNoneMatchMatches(header string, etag string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func acceptsGzip(acceptEncoding string) bool {
	for _, part := range strings.Split(acceptEncoding, ",") {
		encoding := strings.TrimSpace(strings.Split(part, ";")[0])
		if strings.EqualFold(encoding, "gzip") {
			return true
		}
	}
	return false
}

func writeContentJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(status)
		gz := gzip.NewWriter(w)
		_, _ = gz.Write(body)
		_ = gz.Close()
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

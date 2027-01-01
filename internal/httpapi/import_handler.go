package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/bookimport"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/go-chi/chi/v5"
)

const (
	importMultipartOverheadBytes = 1024 * 1024
	importWorkerQueueSize        = 32
	importWorkerTimeout          = 2 * time.Minute
	defaultReviewPageLimit       = 50
)

var nonSlugCharsPattern = regexp.MustCompile(`[^a-z0-9]+`)

type ImportStore interface {
	CreateOrGetImportJob(ctx context.Context, job domain.ImportJob) (domain.ImportJob, bool, error)
	GetImportJobByID(ctx context.Context, jobID string) (domain.ImportJob, error)
	ListImportJobsByOwner(ctx context.Context, ownerID string) ([]domain.ImportJob, error)
	UpdateImportJobState(
		ctx context.Context,
		jobID string,
		status string,
		stageProgress int,
		errorCode string,
		draftItems []domain.ContentItem,
	) (domain.ImportJob, error)
	CancelImportJob(ctx context.Context, jobID string) (domain.ImportJob, error)
	UpsertContentBook(ctx context.Context, book domain.ContentBook, items []domain.ContentItem) (domain.ContentBook, error)
}

type importWorkItem struct {
	job      domain.ImportJob
	filename string
	tempPath string
}

type ImportHandler struct {
	store          ImportStore
	allowedUserIDs map[string]struct{}
	limiter        *contentRateLimiter
	ocr            bookimport.OCRRunner
	translator     bookimport.Translator
	tempDir        string
	queue          chan importWorkItem
	wg             sync.WaitGroup
	closeOnce      sync.Once
	closedMu       sync.RWMutex
	closed         bool
}

func NewImportHandler(
	store ImportStore,
	allowedUserIDs map[string]struct{},
	rateLimitPerMin int,
) *ImportHandler {
	return NewImportHandlerWithDeps(
		store,
		allowedUserIDs,
		rateLimitPerMin,
		bookimport.NewTesseractCLIRunner(),
		nil,
		"",
	)
}

func NewImportHandlerWithDeps(
	store ImportStore,
	allowedUserIDs map[string]struct{},
	rateLimitPerMin int,
	ocr bookimport.OCRRunner,
	translator bookimport.Translator,
	tempDir string,
) *ImportHandler {
	copied := make(map[string]struct{}, len(allowedUserIDs))
	for id := range allowedUserIDs {
		copied[id] = struct{}{}
	}
	if strings.TrimSpace(tempDir) == "" {
		tempDir = filepath.Join(os.TempDir(), "ieum-imports")
	}
	_ = os.MkdirAll(tempDir, 0o700)

	h := &ImportHandler{
		store:          store,
		allowedUserIDs: copied,
		limiter:        newContentRateLimiter(rateLimitPerMin, time.Now),
		ocr:            ocr,
		translator:     translator,
		tempDir:        tempDir,
		queue:          make(chan importWorkItem, importWorkerQueueSize),
	}
	h.wg.Add(1)
	go h.runWorker()
	return h
}

func (h *ImportHandler) Close() {
	h.closeOnce.Do(func() {
		h.closedMu.Lock()
		h.closed = true
		close(h.queue)
		h.closedMu.Unlock()
		h.wg.Wait()
	})
}

func (h *ImportHandler) isAllowed(userID string) bool {
	_, ok := h.allowedUserIDs[userID]
	return ok
}

func (h *ImportHandler) enforceRateLimit(w http.ResponseWriter, userID string) bool {
	if h.limiter.Allow(userID) {
		return true
	}
	w.Header().Set("Retry-After", contentRetryAfterHeader)
	writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
	return false
}

func (h *ImportHandler) CreateImport(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, bookimport.MaxImportFileBytes+importMultipartOverheadBytes)
	if err := r.ParseMultipartForm(4 * 1024 * 1024); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "file exceeds 50 MB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	title := strings.TrimSpace(r.FormValue("title"))
	kind := strings.TrimSpace(r.FormValue("kind"))
	level := strings.TrimSpace(r.FormValue("level"))
	rightsBasis := strings.TrimSpace(r.FormValue("rights_basis"))
	if rightsBasis == "" {
		rightsBasis = domain.RightsBasisPersonalUse
	}
	if err := validateImportMetadata(title, kind, level, rightsBasis); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file field is required")
		return
	}
	defer func() { _ = file.Close() }()

	raw, err := io.ReadAll(io.LimitReader(file, bookimport.MaxImportFileBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if len(raw) > bookimport.MaxImportFileBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "file exceeds 50 MB limit")
		return
	}

	filename := "upload.md"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = filepath.Base(header.Filename)
	}
	if _, err := bookimport.DetectSourceFormat(filename, raw); err != nil {
		if errors.Is(err, bookimport.ErrFileTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		writeError(w, http.StatusUnsupportedMediaType, "unsupported file type; use PDF, Markdown, CSV, or TSV")
		return
	}

	sum := sha256.Sum256(raw)
	checksum := hex.EncodeToString(sum[:])
	jobID, err := auth.NewUUID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate job id")
		return
	}

	jobInput := domain.ImportJob{
		ID:             jobID,
		OwnerID:        userID,
		BookSlug:       buildUserBookSlug(userID, title, checksum),
		SourceChecksum: checksum,
		Title:          title,
		Kind:           kind,
		Level:          level,
		RightsBasis:    rightsBasis,
	}

	job, created, err := h.store.CreateOrGetImportJob(r.Context(), jobInput)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create import job")
		return
	}

	if created {
		tempPath := filepath.Join(h.tempDir, job.ID+"-"+sanitizeFilename(filename))
		if err := os.WriteFile(tempPath, raw, 0o600); err != nil {
			_, _ = h.store.UpdateImportJobState(r.Context(), job.ID, domain.ImportStatusFailed, 0, "temp_write_failed", nil)
			writeError(w, http.StatusInternalServerError, "failed to stage uploaded file")
			return
		}
		if !h.enqueueWork(importWorkItem{
			job:      job,
			filename: filename,
			tempPath: tempPath,
		}) {
			_ = os.Remove(tempPath)
			_, _ = h.store.UpdateImportJobState(r.Context(), job.ID, domain.ImportStatusFailed, 0, "queue_full", nil)
			writeError(w, http.StatusServiceUnavailable, "import queue is busy")
			return
		}
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":         job.ID,
		"book_slug":      job.BookSlug,
		"status":         job.Status,
		"stage_progress": job.StageProgress,
		"created":        created,
	})
}

func (h *ImportHandler) ListImports(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	jobs, err := h.store.ListImportJobsByOwner(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list import jobs")
		return
	}
	if jobs == nil {
		jobs = make([]domain.ImportJob, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (h *ImportHandler) GetImport(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	job, ok := h.loadAuthorizedJob(w, r, userID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *ImportHandler) ListReviewItems(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	job, ok := h.loadAuthorizedJob(w, r, userID)
	if !ok {
		return
	}

	after, err := parseNonNegativeIntParam(r.URL.Query().Get("after"), 0, "after")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit, err := parseClampedLimitParam(r.URL.Query().Get("limit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	reviewItems := make([]domain.ContentItem, 0)
	for _, item := range job.DraftItems {
		if item.Status == domain.ItemStatusNeedsReview && item.Position > after {
			reviewItems = append(reviewItems, item)
		}
	}

	hasMore := false
	if len(reviewItems) > limit {
		hasMore = true
		reviewItems = reviewItems[:limit]
	}
	nextAfter := after
	if len(reviewItems) > 0 {
		nextAfter = reviewItems[len(reviewItems)-1].Position
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"job_id":     job.ID,
		"items":      reviewItems,
		"next_after": nextAfter,
		"has_more":   hasMore,
	})
}

func (h *ImportHandler) PatchReviewItem(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	job, ok := h.loadAuthorizedJob(w, r, userID)
	if !ok {
		return
	}
	if job.Status != domain.ImportStatusAwaitingReview {
		writeError(w, http.StatusConflict, "import job is not awaiting review")
		return
	}

	itemKey := strings.TrimSpace(chi.URLParam(r, "item_key"))
	targetIdx := -1
	for i, item := range job.DraftItems {
		if item.ItemKey == itemKey {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		writeError(w, http.StatusNotFound, "review item not found")
		return
	}

	var body struct {
		Action  string          `json:"action"`
		Chapter string          `json:"chapter"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	updatedDraft := make([]domain.ContentItem, len(job.DraftItems))
	copy(updatedDraft, job.DraftItems)

	var updatedItem domain.ContentItem
	discarded := false
	if strings.EqualFold(strings.TrimSpace(body.Action), "discard") {
		discarded = true
		updatedDraft = append(updatedDraft[:targetIdx], updatedDraft[targetIdx+1:]...)
	} else {
		candidateItem := updatedDraft[targetIdx]
		if strings.TrimSpace(body.Chapter) != "" {
			candidateItem.Chapter = bookimport.NormalizeText(body.Chapter)
		}
		if len(body.Payload) > 0 {
			candidateItem.Payload = body.Payload
		}
		revalidated, err := revalidateDraftItem(job.BookSlug, candidateItem)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updatedDraft[targetIdx] = revalidated
		updatedItem = revalidated
	}

	savedJob, err := h.store.UpdateImportJobState(
		r.Context(),
		job.ID,
		job.Status,
		job.StageProgress,
		"",
		updatedDraft,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update draft item")
		return
	}

	response := map[string]any{
		"job_id":    savedJob.ID,
		"discarded": discarded,
		"counts":    savedJob.Counts,
	}
	if !discarded {
		response["item"] = updatedItem
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *ImportHandler) PublishImport(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	job, ok := h.loadAuthorizedJob(w, r, userID)
	if !ok {
		return
	}
	if job.Status != domain.ImportStatusAwaitingReview {
		writeError(w, http.StatusConflict, "import job is not ready to publish")
		return
	}
	if job.Counts.OK == 0 {
		writeError(w, http.StatusBadRequest, "no approved items to publish")
		return
	}

	book := domain.ContentBook{
		ID:             bookimport.DeterministicUUID(job.BookSlug),
		Slug:           job.BookSlug,
		SourceChecksum: job.SourceChecksum,
		Title:          job.Title,
		Kind:           job.Kind,
		Level:          job.Level,
		Visibility:     domain.VisibilityPrivate,
		OwnerID:        job.OwnerID,
		RightsBasis:    job.RightsBasis,
	}
	savedBook, err := h.store.UpsertContentBook(r.Context(), book, job.DraftItems)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to publish book")
		return
	}

	_, err = h.store.UpdateImportJobState(
		r.Context(),
		job.ID,
		domain.ImportStatusPublished,
		100,
		"",
		job.DraftItems,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update import job status")
		return
	}
	h.removeTempFilesForJob(job.ID)

	writeJSON(w, http.StatusOK, map[string]any{
		"job_id": job.ID,
		"status": domain.ImportStatusPublished,
		"book":   savedBook,
	})
}

func (h *ImportHandler) CancelImport(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if !h.enforceRateLimit(w, userID) {
		return
	}
	job, ok := h.loadAuthorizedJob(w, r, userID)
	if !ok {
		return
	}
	cancelled, err := h.store.CancelImportJob(r.Context(), job.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cancel import job")
		return
	}
	h.removeTempFilesForJob(job.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"job_id": cancelled.ID,
		"status": cancelled.Status,
	})
}

func (h *ImportHandler) loadAuthorizedJob(
	w http.ResponseWriter,
	r *http.Request,
	userID string,
) (domain.ImportJob, bool) {
	jobID := strings.TrimSpace(chi.URLParam(r, "id"))
	job, err := h.store.GetImportJobByID(r.Context(), jobID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "import job not found")
			return domain.ImportJob{}, false
		}
		writeError(w, http.StatusInternalServerError, "failed to load import job")
		return domain.ImportJob{}, false
	}
	if job.OwnerID != userID && !h.isAllowed(userID) {
		writeError(w, http.StatusForbidden, "forbidden: import job access denied")
		return domain.ImportJob{}, false
	}
	return job, true
}

func (h *ImportHandler) enqueueWork(item importWorkItem) bool {
	h.closedMu.RLock()
	defer h.closedMu.RUnlock()
	if h.closed {
		return false
	}
	select {
	case h.queue <- item:
		return true
	default:
		return false
	}
}

func (h *ImportHandler) runWorker() {
	defer h.wg.Done()
	for work := range h.queue {
		h.processWorkItem(work)
	}
}

func (h *ImportHandler) processWorkItem(work importWorkItem) {
	defer func() { _ = os.Remove(work.tempPath) }()

	ctx, cancel := context.WithTimeout(context.Background(), importWorkerTimeout)
	defer cancel()

	latest, err := h.store.GetImportJobByID(ctx, work.job.ID)
	if err == nil && latest.Status == domain.ImportStatusCancelled {
		return
	}

	_, _ = h.store.UpdateImportJobState(ctx, work.job.ID, domain.ImportStatusExtracting, 20, "", nil)
	raw, err := os.ReadFile(work.tempPath)
	if err != nil {
		_, _ = h.store.UpdateImportJobState(ctx, work.job.ID, domain.ImportStatusFailed, 20, "temp_read_failed", nil)
		return
	}

	_, _ = h.store.UpdateImportJobState(ctx, work.job.ID, domain.ImportStatusClassifying, 55, "", nil)
	parsed, _, err := bookimport.BuildBookFromUpload(ctx, bookimport.ImportBuildInput{
		BookSlug:    work.job.BookSlug,
		Title:       work.job.Title,
		Kind:        work.job.Kind,
		Level:       work.job.Level,
		OwnerID:     work.job.OwnerID,
		RightsBasis: work.job.RightsBasis,
		Filename:    work.filename,
		Raw:         raw,
		OCR:         h.ocr,
		Translator:  h.translator,
	})
	if err != nil {
		_, _ = h.store.UpdateImportJobState(ctx, work.job.ID, domain.ImportStatusFailed, 55, mapImportErrorCode(err), nil)
		return
	}

	_, _ = h.store.UpdateImportJobState(ctx, work.job.ID, domain.ImportStatusEnriching, 85, "", nil)
	latest, err = h.store.GetImportJobByID(ctx, work.job.ID)
	if err == nil && latest.Status == domain.ImportStatusCancelled {
		return
	}

	_, _ = h.store.UpdateImportJobState(
		ctx,
		work.job.ID,
		domain.ImportStatusAwaitingReview,
		100,
		"",
		parsed.Items,
	)
}

func (h *ImportHandler) removeTempFilesForJob(jobID string) {
	matches, err := filepath.Glob(filepath.Join(h.tempDir, jobID+"-*"))
	if err != nil {
		return
	}
	for _, match := range matches {
		_ = os.Remove(match)
	}
}

func mapImportErrorCode(err error) string {
	switch {
	case errors.Is(err, bookimport.ErrPageLimitExceeded):
		return "page_limit_exceeded"
	case errors.Is(err, bookimport.ErrOCRUnavailable):
		return "ocr_unavailable"
	case errors.Is(err, bookimport.ErrNoExtractableItems):
		return "no_extractable_items"
	case errors.Is(err, bookimport.ErrUnsupportedMediaType):
		return "unsupported_media_type"
	default:
		return "extract_failed"
	}
}

func validateImportMetadata(title string, kind string, level string, rightsBasis string) error {
	if title == "" {
		return errors.New("title is required")
	}
	switch kind {
	case domain.BookKindVocab, domain.BookKindGrammar, domain.BookKindText:
	default:
		return errors.New("invalid kind: must be kosakata, tata_bahasa, or teks")
	}
	switch level {
	case domain.BookLevelBasic, domain.BookLevelTopik1, domain.BookLevelIntermediate, domain.BookLevelTopik2, domain.BookLevelMixed:
	default:
		return errors.New("invalid level")
	}
	switch rightsBasis {
	case domain.RightsBasisOwnWork, domain.RightsBasisOpenLicense, domain.RightsBasisPersonalUse:
	default:
		return errors.New("invalid rights_basis: must be own_work, open_license, or personal_use")
	}
	return nil
}

func buildUserBookSlug(ownerID string, title string, checksum string) string {
	cleanOwner := strings.ReplaceAll(strings.ToLower(ownerID), "-", "")
	if len(cleanOwner) > 8 {
		cleanOwner = cleanOwner[:8]
	}
	if cleanOwner == "" {
		cleanOwner = "user"
	}
	slugTitle := nonSlugCharsPattern.ReplaceAllString(strings.ToLower(title), "_")
	slugTitle = strings.Trim(slugTitle, "_")
	if slugTitle == "" {
		slugTitle = "book"
	}
	if len(slugTitle) > 32 {
		slugTitle = strings.Trim(slugTitle[:32], "_")
	}
	shortSum := checksum
	if len(shortSum) > 6 {
		shortSum = shortSum[:6]
	}
	return fmt.Sprintf("u_%s_%s_%s", cleanOwner, slugTitle, shortSum)
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return "upload.bin"
	}
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, base)
}

func revalidateDraftItem(bookSlug string, item domain.ContentItem) (domain.ContentItem, error) {
	candidate := bookimport.CandidateItem{
		Chapter: item.Chapter,
		Type:    item.Type,
	}

	switch item.Type {
	case domain.ItemTypeVocabCard:
		var payload bookimport.VocabCardPayload
		if err := json.Unmarshal(item.Payload, &payload); err != nil {
			return domain.ContentItem{}, errors.New("invalid vocab payload")
		}
		payload.ReviewReason = ""
		if payload.Romanization == "" && bookimport.ContainsHangul(payload.Korean) {
			payload.Romanization = bookimport.RomanizeKorean(payload.Korean)
		}
		candidate.Payload = payload
	case domain.ItemTypeMultipleChoice:
		var payload bookimport.MultipleChoicePayload
		if err := json.Unmarshal(item.Payload, &payload); err != nil {
			return domain.ContentItem{}, errors.New("invalid multiple choice payload")
		}
		payload.ReviewReason = ""
		candidate.Payload = payload
	case domain.ItemTypeGrammar:
		var payload bookimport.GrammarPayload
		if err := json.Unmarshal(item.Payload, &payload); err != nil {
			return domain.ContentItem{}, errors.New("invalid grammar payload")
		}
		payload.ReviewReason = ""
		candidate.Payload = payload
	case domain.ItemTypeReading:
		var payload bookimport.ReadingPayload
		if err := json.Unmarshal(item.Payload, &payload); err != nil {
			return domain.ContentItem{}, errors.New("invalid reading payload")
		}
		payload.ReviewReason = ""
		candidate.Payload = payload
	default:
		return domain.ContentItem{}, errors.New("unsupported item type")
	}

	validated, _, err := bookimport.BuildValidatedItems(item.BookID, bookSlug, []bookimport.CandidateItem{candidate})
	if err != nil || len(validated) == 0 {
		return domain.ContentItem{}, errors.New("failed to validate item")
	}
	result := validated[0]
	result.ID = item.ID
	result.ItemKey = item.ItemKey
	result.Position = item.Position
	return result, nil
}

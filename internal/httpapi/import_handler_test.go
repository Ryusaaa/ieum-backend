package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

type memoryImportStore struct {
	mu    sync.Mutex
	jobs  map[string]domain.ImportJob
	books map[string]domain.ContentBook
	items map[string][]domain.ContentItem
}

func newMemoryImportStore() *memoryImportStore {
	return &memoryImportStore{
		jobs:  make(map[string]domain.ImportJob),
		books: make(map[string]domain.ContentBook),
		items: make(map[string][]domain.ContentItem),
	}
}

func (m *memoryImportStore) CreateOrGetImportJob(_ context.Context, job domain.ImportJob) (domain.ImportJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, existing := range m.jobs {
		if existing.OwnerID == job.OwnerID && existing.SourceChecksum == job.SourceChecksum {
			if existing.Status != domain.ImportStatusFailed && existing.Status != domain.ImportStatusCancelled {
				return existing, false, nil
			}
			job.ID = id
			job.Status = domain.ImportStatusQueued
			job.CreatedAt = existing.CreatedAt
			job.UpdatedAt = time.Now().UTC()
			m.jobs[id] = job
			return job, true, nil
		}
	}
	now := time.Now().UTC()
	job.Status = domain.ImportStatusQueued
	job.CreatedAt = now
	job.UpdatedAt = now
	m.jobs[job.ID] = job
	return job, true, nil
}

func (m *memoryImportStore) GetImportJobByID(_ context.Context, jobID string) (domain.ImportJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return domain.ImportJob{}, repository.ErrNotFound
	}
	return job, nil
}

func (m *memoryImportStore) ListImportJobsByOwner(_ context.Context, ownerID string) ([]domain.ImportJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []domain.ImportJob
	for _, job := range m.jobs {
		if job.OwnerID == ownerID {
			list = append(list, job)
		}
	}
	return list, nil
}

func (m *memoryImportStore) UpdateImportJobState(
	_ context.Context,
	jobID string,
	status string,
	stageProgress int,
	errorCode string,
	draftItems []domain.ContentItem,
) (domain.ImportJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return domain.ImportJob{}, repository.ErrNotFound
	}
	job.Status = status
	job.StageProgress = stageProgress
	job.ErrorCode = errorCode
	if draftItems != nil {
		copied := make([]domain.ContentItem, len(draftItems))
		copy(copied, draftItems)
		job.DraftItems = copied
	}
	job.Counts = domain.ComputeImportJobCounts(job.DraftItems)
	job.UpdatedAt = time.Now().UTC()
	m.jobs[jobID] = job
	return job, nil
}

func (m *memoryImportStore) CancelImportJob(_ context.Context, jobID string) (domain.ImportJob, error) {
	return m.UpdateImportJobState(context.Background(), jobID, domain.ImportStatusCancelled, 0, "", []domain.ContentItem{})
}

func (m *memoryImportStore) UpsertContentBook(_ context.Context, book domain.ContentBook, items []domain.ContentItem) (domain.ContentBook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	okCount := 0
	for _, item := range items {
		if item.Status == domain.ItemStatusOK {
			okCount++
		}
	}
	book.Version = 1
	book.ItemCount = okCount
	book.UpdatedAt = time.Now().UTC()
	m.books[book.Slug] = book
	m.items[book.Slug] = items
	return book, nil
}

func newImportUploadRequest(
	t *testing.T,
	token string,
	filename string,
	content []byte,
	fields map[string]string,
) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write file bytes: %v", err)
	}
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/content/imports", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestImportLifecycleReviewAndPublish(t *testing.T) {
	store := newMemoryImportStore()
	handler := NewImportHandlerWithDeps(store, nil, 60, nil, nil, t.TempDir())
	defer handler.Close()

	secret := "test-import-secret"
	ownerToken, err := auth.SignAccessToken("11111111-1111-1111-1111-111111111111", secret, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("sign owner token: %v", err)
	}
	otherToken, err := auth.SignAccessToken("22222222-2222-2222-2222-222222222222", secret, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("sign other token: %v", err)
	}

	router := NewRouterWithDeps(RouterDeps{
		ImportHandler: handler,
		JWTSecret:     secret,
	})

	md := "# 제1과\n사과 - apple\n\n다음 중 맞는 것은?\n1) 사과\n2) 바나나\n\n학교 - school\n"
	fields := map[string]string{
		"title":        "Catatan Pribadi",
		"kind":         "kosakata",
		"level":        "basic",
		"rights_basis": "personal_use",
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, newImportUploadRequest(t, ownerToken, "notes.md", []byte(md), fields))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}

	var createResp struct {
		JobID   string `json:"job_id"`
		Created bool   `json:"created"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if !createResp.Created || createResp.JobID == "" {
		t.Fatalf("expected created job, got %+v", createResp)
	}

	recDup := httptest.NewRecorder()
	router.ServeHTTP(recDup, newImportUploadRequest(t, ownerToken, "notes.md", []byte(md), fields))
	if recDup.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for duplicate checksum, got %d", recDup.Code)
	}
	var dupResp struct {
		JobID   string `json:"job_id"`
		Created bool   `json:"created"`
	}
	_ = json.Unmarshal(recDup.Body.Bytes(), &dupResp)
	if dupResp.Created || dupResp.JobID != createResp.JobID {
		t.Fatalf("expected idempotent job %s, got %+v", createResp.JobID, dupResp)
	}

	deadline := time.Now().Add(3 * time.Second)
	var jobResp domain.ImportJob
	for time.Now().Before(deadline) {
		getRec := httptest.NewRecorder()
		getReq := httptest.NewRequest(http.MethodGet, "/v1/content/imports/"+createResp.JobID, nil)
		getReq.Header.Set("Authorization", "Bearer "+ownerToken)
		router.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusOK {
			t.Fatalf("get job failed: %d", getRec.Code)
		}
		_ = json.Unmarshal(getRec.Body.Bytes(), &jobResp)
		if jobResp.Status == domain.ImportStatusAwaitingReview {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if jobResp.Status != domain.ImportStatusAwaitingReview {
		t.Fatalf("expected awaiting_review, got %s", jobResp.Status)
	}
	if jobResp.Counts.OK != 2 || jobResp.Counts.NeedsReview != 1 {
		t.Fatalf("expected 2 ok + 1 needs_review, got %+v", jobResp.Counts)
	}

	forbiddenRec := httptest.NewRecorder()
	forbiddenReq := httptest.NewRequest(http.MethodGet, "/v1/content/imports/"+createResp.JobID, nil)
	forbiddenReq.Header.Set("Authorization", "Bearer "+otherToken)
	router.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner, got %d", forbiddenRec.Code)
	}

	reviewRec := httptest.NewRecorder()
	reviewReq := httptest.NewRequest(http.MethodGet, "/v1/content/imports/"+createResp.JobID+"/review", nil)
	reviewReq.Header.Set("Authorization", "Bearer "+ownerToken)
	router.ServeHTTP(reviewRec, reviewReq)
	if reviewRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on review list, got %d", reviewRec.Code)
	}
	var reviewResp struct {
		Items []domain.ContentItem `json:"items"`
	}
	_ = json.Unmarshal(reviewRec.Body.Bytes(), &reviewResp)
	if len(reviewResp.Items) != 1 {
		t.Fatalf("expected 1 review item, got %d", len(reviewResp.Items))
	}

	patchBody := `{"payload":{"prompt":"다음 중 과일은 무엇입니까?","choices":["사과","책상","창문","의자"],"answer_index":0}}`
	patchRec := httptest.NewRecorder()
	patchReq := httptest.NewRequest(
		http.MethodPatch,
		"/v1/content/imports/"+createResp.JobID+"/items/"+reviewResp.Items[0].ItemKey,
		strings.NewReader(patchBody),
	)
	patchReq.Header.Set("Authorization", "Bearer "+ownerToken)
	patchReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on patch, got %d: %s", patchRec.Code, patchRec.Body.String())
	}

	publishRec := httptest.NewRecorder()
	publishReq := httptest.NewRequest(http.MethodPost, "/v1/content/imports/"+createResp.JobID+"/publish", nil)
	publishReq.Header.Set("Authorization", "Bearer "+ownerToken)
	router.ServeHTTP(publishRec, publishReq)
	if publishRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on publish, got %d: %s", publishRec.Code, publishRec.Body.String())
	}
	var pubResp struct {
		Status string             `json:"status"`
		Book   domain.ContentBook `json:"book"`
	}
	_ = json.Unmarshal(publishRec.Body.Bytes(), &pubResp)
	if pubResp.Status != domain.ImportStatusPublished || pubResp.Book.Visibility != domain.VisibilityPrivate || pubResp.Book.ItemCount != 3 {
		t.Fatalf("unexpected publish response: %+v", pubResp)
	}
}

func TestImportValidationAndCancel(t *testing.T) {
	store := newMemoryImportStore()
	handler := NewImportHandlerWithDeps(store, nil, 60, nil, nil, t.TempDir())
	defer handler.Close()

	secret := "test-import-secret"
	token, _ := auth.SignAccessToken("11111111-1111-1111-1111-111111111111", secret, time.Hour, time.Now())
	router := NewRouterWithDeps(RouterDeps{ImportHandler: handler, JWTSecret: secret})

	fields := map[string]string{
		"title":        "Bad File",
		"kind":         "kosakata",
		"level":        "basic",
		"rights_basis": "personal_use",
	}
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, newImportUploadRequest(t, token, "photo.png", []byte{0x89, 'P', 'N', 'G', 0x0D}, fields))
	if badRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for PNG, got %d", badRec.Code)
	}

	okRec := httptest.NewRecorder()
	router.ServeHTTP(okRec, newImportUploadRequest(t, token, "cancel.md", []byte("물 - water\n"), fields))
	if okRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", okRec.Code)
	}
	var createResp struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(okRec.Body.Bytes(), &createResp)

	delRec := httptest.NewRecorder()
	delReq := httptest.NewRequest(http.MethodDelete, "/v1/content/imports/"+createResp.JobID, nil)
	delReq.Header.Set("Authorization", "Bearer "+token)
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d", delRec.Code)
	}
}

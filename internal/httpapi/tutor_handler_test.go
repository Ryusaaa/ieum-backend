package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/tutor"
)

func TestTutorStreamSSEWithFakeProvider(t *testing.T) {
	secret := "tutor-secret"
	provider := tutor.FakeProvider{Tokens: []string{"안녕", "하세요"}}
	router := NewRouter(fakePinger{}, nil, nil, nil, nil, NewTutorHandler(provider), nil, secret)
	token, _ := auth.SignAccessToken("user-1", secret, 15*time.Minute, time.Now())

	req := httptest.NewRequest(http.MethodPost, "/v1/tutor/stream", bytes.NewBufferString(`{"prompt":"Apa arti 안녕?"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"token":"안녕"`) || !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("unexpected SSE body: %s", body)
	}

	emptyReq := httptest.NewRequest(http.MethodPost, "/v1/tutor/stream", bytes.NewBufferString(`{"prompt":"  "}`))
	emptyReq.Header.Set("Authorization", "Bearer "+token)
	emptyRec := httptest.NewRecorder()
	router.ServeHTTP(emptyRec, emptyReq)
	if emptyRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty prompt, got %d", emptyRec.Code)
	}
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/tutor"
)

type failingProvider struct{}

func (failingProvider) StreamReply(_ context.Context, _ tutor.ChatRequest) (<-chan string, <-chan error) {
	tok := make(chan string)
	errCh := make(chan error, 1)
	close(tok)
	errCh <- errors.New("primary upstream down")
	close(errCh)
	return tok, errCh
}

func TestTutorTurnsTypedSSEAndFallback(t *testing.T) {
	fallback := tutor.FakeProvider{
		Tokens: []string{
			"안녕하세요! ",
			"학교에 가요.\n",
			"Feedback: Partikel '에' dipakai untuk tujuan.",
		},
	}
	router := tutor.NewStaticRouter(failingProvider{}, fallback)
	quota := tutor.NewQuotaTracker(tutor.DefaultQuotaConfig())
	handler := NewTutorHandlerWithRouter(router, nil, quota)

	secret := "tutor-turns-secret"
	token, err := auth.SignAccessToken("11111111-1111-1111-1111-111111111111", secret, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	httpRouter := NewRouterWithDeps(RouterDeps{
		TutorHandler: handler,
		JWTSecret:    secret,
	})

	req := httptest.NewRequest(
		http.MethodPost,
		"/v1/tutor/turns",
		strings.NewReader(`{"prompt":"학교 가요","language":"id","mode":"cascade"}`),
	)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	httpRouter.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, marker := range []string{"event: token", "event: clause", "event: correction", "event: usage", "event: done"} {
		if !strings.Contains(body, marker) {
			t.Fatalf("expected %q in SSE body, got:\n%s", marker, body)
		}
	}

	quotaReq := httptest.NewRequest(http.MethodGet, "/v1/tutor/quota", nil)
	quotaReq.Header.Set("Authorization", "Bearer "+token)
	quotaRec := httptest.NewRecorder()
	httpRouter.ServeHTTP(quotaRec, quotaReq)
	if quotaRec.Code != http.StatusOK || !strings.Contains(quotaRec.Body.String(), `"chat_remaining_today":199`) {
		t.Fatalf("unexpected quota response: %d %s", quotaRec.Code, quotaRec.Body.String())
	}

	legacyHandler := NewTutorHandlerWithRouter(tutor.NewStaticRouter(fallback), nil, quota)
	legacyRouter := NewRouterWithDeps(RouterDeps{
		TutorHandler: legacyHandler,
		JWTSecret:    secret,
	})
	streamReq := httptest.NewRequest(
		http.MethodPost,
		"/v1/tutor/stream",
		strings.NewReader(`{"prompt":"안녕하세요","language":"id"}`),
	)
	streamReq.Header.Set("Authorization", "Bearer "+token)
	streamReq.Header.Set("Content-Type", "application/json")
	streamRec := httptest.NewRecorder()
	legacyRouter.ServeHTTP(streamRec, streamReq)
	if streamRec.Code != http.StatusOK || !strings.Contains(streamRec.Body.String(), "data: [DONE]") {
		t.Fatalf("legacy /v1/tutor/stream failed: %d %s", streamRec.Code, streamRec.Body.String())
	}
}

func TestTutorTurnsReturns429WhenQuotaExceeded(t *testing.T) {
	router := tutor.NewStaticRouter(tutor.FakeProvider{})
	quota := tutor.NewQuotaTracker(tutor.QuotaConfig{
		ChatPerMinute:        1,
		ChatPerDay:           10,
		CascadeMinutesPerDay: 30,
		PremiumMinutesPerDay: 5,
	})
	handler := NewTutorHandlerWithRouter(router, nil, quota)

	secret := "tutor-turns-secret"
	token, _ := auth.SignAccessToken("11111111-1111-1111-1111-111111111111", secret, time.Hour, time.Now())
	httpRouter := NewRouterWithDeps(RouterDeps{TutorHandler: handler, JWTSecret: secret})

	req1 := httptest.NewRequest(http.MethodPost, "/v1/tutor/turns", strings.NewReader(`{"prompt":"안녕","language":"id"}`))
	req1.Header.Set("Authorization", "Bearer "+token)
	rec1 := httptest.NewRecorder()
	httpRouter.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first turn, got %d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/v1/tutor/turns", strings.NewReader(`{"prompt":"안녕","language":"id"}`))
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()
	httpRouter.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests || rec2.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d (Retry-After=%q)", rec2.Code, rec2.Header().Get("Retry-After"))
	}
}

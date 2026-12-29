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

type stubRealtimeProvider struct {
	closed bool
}

func (s *stubRealtimeProvider) CreateSession(_ context.Context, _ tutor.VoiceSessionRequest) (tutor.VoiceSession, error) {
	return tutor.VoiceSession{
		SessionID:  "vs-1",
		Transport:  "websocket",
		Token:      "ephemeral-tok",
		MaxSeconds: 900,
		ExpiresAt:  time.Now().UTC().Add(10 * time.Minute),
	}, nil
}

func (s *stubRealtimeProvider) CloseSession(_ context.Context, _ string) (tutor.VoiceUsage, error) {
	s.closed = true
	return tutor.VoiceUsage{ActiveSeconds: 120, CostUSD: 0.03}, nil
}

func TestVoiceSessionsLifecycleAndGuardrailTermination(t *testing.T) {
	secret := "voice-session-secret"
	u1Token, _ := auth.SignAccessToken("11111111-1111-1111-1111-111111111111", secret, time.Hour, time.Now())
	u2Token, _ := auth.SignAccessToken("22222222-2222-2222-2222-222222222222", secret, time.Hour, time.Now())

	noRealtimeHandler := NewTutorHandlerWithRouter(tutor.NewStaticRouter(tutor.FakeProvider{}), nil, nil)
	noRealtimeRouter := NewRouterWithDeps(RouterDeps{TutorHandler: noRealtimeHandler, JWTSecret: secret})
	unavailRec := httptest.NewRecorder()
	unavailReq := httptest.NewRequest(http.MethodPost, "/v1/tutor/voice/sessions", strings.NewReader(`{"language":"id"}`))
	unavailReq.Header.Set("Authorization", "Bearer "+u1Token)
	noRealtimeRouter.ServeHTTP(unavailRec, unavailReq)
	if unavailRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when realtime unconfigured, got %d", unavailRec.Code)
	}

	rt := &stubRealtimeProvider{}
	router := tutor.StaticRouter{
		DefaultText:    []tutor.TextProvider{tutor.FakeProvider{}},
		RealtimeChains: map[tutor.Tier][]tutor.RealtimeProvider{tutor.TierPremium: {rt}},
	}
	quota := tutor.NewQuotaTracker(tutor.DefaultQuotaConfig())
	handler := NewTutorHandlerWithRouter(router, nil, quota)
	httpRouter := NewRouterWithDeps(RouterDeps{TutorHandler: handler, JWTSecret: secret})

	createRec := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/v1/tutor/voice/sessions", strings.NewReader(`{"language":"ko"}`))
	createReq.Header.Set("Authorization", "Bearer "+u1Token)
	httpRouter.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated || !strings.Contains(createRec.Body.String(), `"max_seconds":600`) {
		t.Fatalf("expected 201 clamped max_seconds=600, got %d %s", createRec.Code, createRec.Body.String())
	}

	dupRec := httptest.NewRecorder()
	dupReq := httptest.NewRequest(http.MethodPost, "/v1/tutor/voice/sessions", strings.NewReader(`{"language":"ko"}`))
	dupReq.Header.Set("Authorization", "Bearer "+u1Token)
	httpRouter.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for concurrent voice session, got %d", dupRec.Code)
	}

	forbiddenRec := httptest.NewRecorder()
	forbiddenReq := httptest.NewRequest(http.MethodDelete, "/v1/tutor/voice/sessions/vs-1", nil)
	forbiddenReq.Header.Set("Authorization", "Bearer "+u2Token)
	httpRouter.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong owner, got %d", forbiddenRec.Code)
	}

	for i := 0; i < 3; i++ {
		evRec := httptest.NewRecorder()
		evReq := httptest.NewRequest(
			http.MethodPost,
			"/v1/tutor/voice/sessions/vs-1/events",
			strings.NewReader(`{"role":"user","transcript":"bitcoin forex trading","active_seconds":30}`),
		)
		evReq.Header.Set("Authorization", "Bearer "+u1Token)
		httpRouter.ServeHTTP(evRec, evReq)
		if i == 2 && !strings.Contains(evRec.Body.String(), `"terminated"`) {
			t.Fatalf("expected termination on 3rd violation, got %s", evRec.Body.String())
		}
	}
	if !rt.closed {
		t.Fatal("expected realtime provider session closed after violation termination")
	}
}

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Ryusaaa/ieum-backend/internal/tutor"
)

type TutorSandboxStore interface {
	GetTutorSandbox(ctx context.Context, userID string) (tutor.SandboxConfig, error)
	UpsertTutorSandbox(ctx context.Context, userID string, cfg tutor.SandboxConfig) (tutor.SandboxConfig, error)
}

type TutorHandler struct {
	provider      tutor.Provider
	router        tutor.Router
	sandbox       TutorSandboxStore
	quota         *tutor.QuotaTracker
	voiceOnce     sync.Once
	voiceSessions *voiceSessionRegistry
}

func NewTutorHandler(provider tutor.Provider) *TutorHandler {
	return &TutorHandler{
		provider: provider,
		router:   tutor.NewStaticRouter(provider),
		quota:    tutor.NewQuotaTracker(tutor.DefaultQuotaConfig()),
	}
}

func NewTutorHandlerWithSandbox(provider tutor.Provider, sandbox TutorSandboxStore) *TutorHandler {
	return &TutorHandler{
		provider: provider,
		router:   tutor.NewStaticRouter(provider),
		sandbox:  sandbox,
		quota:    tutor.NewQuotaTracker(tutor.DefaultQuotaConfig()),
	}
}

func NewTutorHandlerWithRouter(
	router tutor.Router,
	sandbox TutorSandboxStore,
	quota *tutor.QuotaTracker,
) *TutorHandler {
	if quota == nil {
		quota = tutor.NewQuotaTracker(tutor.DefaultQuotaConfig())
	}
	var primary tutor.Provider
	if router != nil {
		if chain := router.Text(tutor.TaskChat); len(chain) > 0 {
			primary = chain[0]
		}
	}
	return &TutorHandler{
		provider: primary,
		router:   router,
		sandbox:  sandbox,
		quota:    quota,
	}
}

func (h *TutorHandler) GetSandbox(w http.ResponseWriter, r *http.Request) {
	if h.sandbox == nil {
		writeJSON(w, http.StatusOK, tutor.DefaultSandboxConfig())
		return
	}
	userID := UserIDFromContext(r.Context())
	cfg, err := h.sandbox.GetTutorSandbox(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tutor sandbox")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (h *TutorHandler) UpdateSandbox(w http.ResponseWriter, r *http.Request) {
	var cfg tutor.SandboxConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if h.sandbox == nil {
		writeJSON(w, http.StatusOK, cfg.Normalized())
		return
	}
	userID := UserIDFromContext(r.Context())
	saved, err := h.sandbox.UpsertTutorSandbox(r.Context(), userID, cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save tutor sandbox")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *TutorHandler) PreviewSandbox(w http.ResponseWriter, r *http.Request) {
	var req tutor.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, tutor.ErrEmptyPrompt.Error())
		return
	}
	if req.Sandbox == nil && h.sandbox != nil {
		userID := UserIDFromContext(r.Context())
		if saved, err := h.sandbox.GetTutorSandbox(r.Context(), userID); err == nil {
			req.Sandbox = &saved
		}
	}
	h.writeSSE(w, r, tutor.FakeProvider{}, req)
}

func (h *TutorHandler) Stream(w http.ResponseWriter, r *http.Request) {
	var req tutor.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, tutor.ErrEmptyPrompt.Error())
		return
	}
	if req.Sandbox == nil && h.sandbox != nil {
		userID := UserIDFromContext(r.Context())
		if saved, err := h.sandbox.GetTutorSandbox(r.Context(), userID); err == nil {
			req.Sandbox = &saved
		}
	}
	h.writeSSE(w, r, h.provider, req)
}

func (h *TutorHandler) writeSSE(
	w http.ResponseWriter,
	r *http.Request,
	provider tutor.Provider,
	req tutor.ChatRequest,
) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	tokensCh, errCh := provider.StreamReply(r.Context(), req)
	for tok := range tokensCh {
		payload, _ := json.Marshal(map[string]string{"token": tok})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
		flusher.Flush()
	}
	if err := <-errCh; err != nil {
		errPayload, _ := json.Marshal(map[string]string{"error": err.Error()})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", errPayload)
		flusher.Flush()
		return
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	flusher.Flush()
}

func (h *TutorHandler) GetQuota(w http.ResponseWriter, r *http.Request) {
	if h.quota == nil {
		writeJSON(w, http.StatusOK, tutor.NewQuotaTracker(tutor.DefaultQuotaConfig()).Status(UserIDFromContext(r.Context())))
		return
	}
	userID := UserIDFromContext(r.Context())
	writeJSON(w, http.StatusOK, h.quota.Status(userID))
}

func (h *TutorHandler) Turns(w http.ResponseWriter, r *http.Request) {
	var req tutor.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, tutor.ErrEmptyPrompt.Error())
		return
	}

	userID := UserIDFromContext(r.Context())
	if h.quota != nil {
		allowed, retryAfter, reason := h.quota.AllowTurn(userID, req.Mode)
		if !allowed {
			if retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			}
			writeError(w, http.StatusTooManyRequests, reason)
			return
		}
	}

	if req.Sandbox == nil && h.sandbox != nil {
		if saved, err := h.sandbox.GetTutorSandbox(r.Context(), userID); err == nil {
			req.Sandbox = &saved
		}
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	providers := h.providersForRequest(req)
	if len(providers) == 0 {
		writeError(w, http.StatusServiceUnavailable, "no tutor provider configured")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	splitter := tutor.NewClauseAccumulator(req.Language)
	var fullText strings.Builder
	var lastErr error
	streamedAny := false

	for _, provider := range providers {
		if r.Context().Err() != nil {
			return
		}
		tokensCh, errCh := provider.StreamReply(r.Context(), req)
		emittedFromProvider := false
		for tok := range tokensCh {
			if tok == "" {
				continue
			}
			emittedFromProvider = true
			streamedAny = true
			fullText.WriteString(tok)
			writeTypedSSE(w, flusher, "token", map[string]string{"token": tok})
			for _, clause := range splitter.Push(tok) {
				writeTypedSSE(w, flusher, "clause", clause)
			}
		}
		if err := <-errCh; err != nil {
			lastErr = err
			if !emittedFromProvider && r.Context().Err() == nil {
				continue
			}
			writeTypedSSE(w, flusher, "error", map[string]string{
				"code":    "upstream_error",
				"message": err.Error(),
			})
			return
		}
		lastErr = nil
		break
	}

	if !streamedAny && lastErr != nil {
		writeTypedSSE(w, flusher, "error", map[string]string{
			"code":    "provider_unavailable",
			"message": lastErr.Error(),
		})
		return
	}

	for _, clause := range splitter.Flush() {
		writeTypedSSE(w, flusher, "clause", clause)
	}

	targetLevel := 1
	if req.Sandbox != nil {
		targetLevel = req.Sandbox.Normalized().TargetLevel
	}
	if correction := tutor.ExtractStructuredCorrection(fullText.String(), req.Prompt, targetLevel); correction != nil {
		writeTypedSSE(w, flusher, "correction", correction)
	}

	usagePayload := map[string]any{
		"input_chars":  utf8.RuneCountInString(req.Prompt),
		"output_chars": utf8.RuneCountInString(fullText.String()),
	}
	if h.quota != nil {
		if strings.EqualFold(strings.TrimSpace(req.Mode), "cascade") {
			h.quota.RecordCascadeSeconds(userID, 15)
		}
		usagePayload["quota"] = h.quota.Status(userID)
	}
	writeTypedSSE(w, flusher, "usage", usagePayload)
	writeTypedSSE(w, flusher, "done", map[string]bool{"ok": true})
}

func (h *TutorHandler) providersForRequest(req tutor.ChatRequest) []tutor.Provider {
	if req.Sandbox != nil && req.Sandbox.UseSandboxMock {
		return []tutor.Provider{tutor.FakeProvider{}}
	}
	if h.router != nil {
		if chain := h.router.Text(tutor.TaskForMode(req.Mode)); len(chain) > 0 {
			return chain
		}
	}
	if h.provider != nil {
		return []tutor.Provider{h.provider}
	}
	return nil
}

func writeTypedSSE(w http.ResponseWriter, flusher http.Flusher, event string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
	flusher.Flush()
}

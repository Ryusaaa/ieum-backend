package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/Ryusaaa/ieum-backend/internal/tutor"
)

type TutorSandboxStore interface {
	GetTutorSandbox(ctx context.Context, userID string) (tutor.SandboxConfig, error)
	UpsertTutorSandbox(ctx context.Context, userID string, cfg tutor.SandboxConfig) (tutor.SandboxConfig, error)
}

type TutorHandler struct {
	provider tutor.Provider
	sandbox  TutorSandboxStore
}

func NewTutorHandler(provider tutor.Provider) *TutorHandler {
	return &TutorHandler{provider: provider}
}

func NewTutorHandlerWithSandbox(provider tutor.Provider, sandbox TutorSandboxStore) *TutorHandler {
	return &TutorHandler{provider: provider, sandbox: sandbox}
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

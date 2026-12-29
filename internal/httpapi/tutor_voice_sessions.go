package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/tutor"
	"github.com/go-chi/chi/v5"
)

const (
	maxPremiumSessionSeconds   = 600
	maxRepeatedVoiceViolations = 3
)

type activeVoiceSession struct {
	session       tutor.VoiceSession
	userID        string
	provider      tutor.RealtimeProvider
	activeSeconds int
	violations    int
	startedAt     time.Time
}

type voiceSessionRegistry struct {
	mu           sync.Mutex
	byID         map[string]*activeVoiceSession
	activeByUser map[string]string
}

func newVoiceSessionRegistry() *voiceSessionRegistry {
	return &voiceSessionRegistry{
		byID:         make(map[string]*activeVoiceSession),
		activeByUser: make(map[string]string),
	}
}

func (h *TutorHandler) ensureVoiceRegistry() *voiceSessionRegistry {
	h.voiceOnce.Do(func() {
		h.voiceSessions = newVoiceSessionRegistry()
	})
	return h.voiceSessions
}

func (h *TutorHandler) CreateVoiceSession(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if h.quota != nil {
		allowed, retryAfter, reason := h.quota.AllowPremiumSession(userID)
		if !allowed {
			if retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			}
			writeError(w, http.StatusTooManyRequests, reason)
			return
		}
	}

	reg := h.ensureVoiceRegistry()
	reg.mu.Lock()
	if _, exists := reg.activeByUser[userID]; exists {
		reg.mu.Unlock()
		writeError(w, http.StatusConflict, "active voice session already exists")
		return
	}
	reg.mu.Unlock()

	var providers []tutor.RealtimeProvider
	if h.router != nil {
		providers = h.router.Realtime(tutor.TierPremium)
	}
	if len(providers) == 0 {
		writeError(w, http.StatusServiceUnavailable, "realtime_provider_not_configured")
		return
	}

	var reqBody struct {
		Language string `json:"language"`
	}
	_ = json.NewDecoder(r.Body).Decode(&reqBody)

	var created tutor.VoiceSession
	var usedProvider tutor.RealtimeProvider
	var lastErr error
	for _, provider := range providers {
		session, err := provider.CreateSession(r.Context(), tutor.VoiceSessionRequest{
			UserID:   userID,
			Language: reqBody.Language,
			Tier:     tutor.TierPremium,
		})
		if err == nil {
			created = session
			usedProvider = provider
			break
		}
		lastErr = err
	}
	if usedProvider == nil {
		msg := "failed to create voice session"
		if lastErr != nil {
			msg = lastErr.Error()
		}
		writeError(w, http.StatusBadGateway, msg)
		return
	}

	if created.MaxSeconds <= 0 || created.MaxSeconds > maxPremiumSessionSeconds {
		created.MaxSeconds = maxPremiumSessionSeconds
	}
	if created.ExpiresAt.IsZero() {
		created.ExpiresAt = time.Now().UTC().Add(time.Duration(created.MaxSeconds) * time.Second)
	}

	reg.mu.Lock()
	if _, exists := reg.activeByUser[userID]; exists {
		reg.mu.Unlock()
		_, _ = usedProvider.CloseSession(r.Context(), created.SessionID)
		writeError(w, http.StatusConflict, "active voice session already exists")
		return
	}
	reg.byID[created.SessionID] = &activeVoiceSession{
		session:   created,
		userID:    userID,
		provider:  usedProvider,
		startedAt: time.Now().UTC(),
	}
	reg.activeByUser[userID] = created.SessionID
	reg.mu.Unlock()

	writeJSON(w, http.StatusCreated, created)
}

func (h *TutorHandler) RecordVoiceSessionEvent(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	sessionID := strings.TrimSpace(chi.URLParam(r, "id"))

	var body struct {
		Role          string `json:"role"`
		Transcript    string `json:"transcript"`
		ActiveSeconds int    `json:"active_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	reg := h.ensureVoiceRegistry()
	reg.mu.Lock()
	entry, ok := reg.byID[sessionID]
	if !ok {
		reg.mu.Unlock()
		writeError(w, http.StatusNotFound, "voice session not found")
		return
	}
	if entry.userID != userID {
		reg.mu.Unlock()
		writeError(w, http.StatusForbidden, "forbidden: voice session access denied")
		return
	}

	deltaSeconds := 0
	if body.ActiveSeconds > entry.activeSeconds {
		deltaSeconds = body.ActiveSeconds - entry.activeSeconds
		entry.activeSeconds = body.ActiveSeconds
	}
	if strings.EqualFold(strings.TrimSpace(body.Role), "user") &&
		tutor.ClassifyTranscriptViolation(body.Transcript) {
		entry.violations++
	}
	shouldTerminate := entry.violations >= maxRepeatedVoiceViolations
	provider := entry.provider
	activeTotal := entry.activeSeconds
	if shouldTerminate {
		delete(reg.byID, sessionID)
		if reg.activeByUser[userID] == sessionID {
			delete(reg.activeByUser, userID)
		}
	}
	reg.mu.Unlock()

	if h.quota != nil && deltaSeconds > 0 {
		h.quota.RecordPremiumSeconds(userID, deltaSeconds)
	}
	if shouldTerminate {
		if usage, err := provider.CloseSession(r.Context(), sessionID); err == nil && h.quota != nil {
			h.quota.RecordSpendUSD(usage.CostUSD)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"session_id":     sessionID,
			"status":         "terminated",
			"reason":         "guardrail_violation",
			"active_seconds": activeTotal,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":     sessionID,
		"status":         "active",
		"active_seconds": activeTotal,
	})
}

func (h *TutorHandler) CloseVoiceSession(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	sessionID := strings.TrimSpace(chi.URLParam(r, "id"))

	reg := h.ensureVoiceRegistry()
	reg.mu.Lock()
	entry, ok := reg.byID[sessionID]
	if !ok {
		reg.mu.Unlock()
		writeError(w, http.StatusNotFound, "voice session not found")
		return
	}
	if entry.userID != userID {
		reg.mu.Unlock()
		writeError(w, http.StatusForbidden, "forbidden: voice session access denied")
		return
	}
	delete(reg.byID, sessionID)
	if reg.activeByUser[userID] == sessionID {
		delete(reg.activeByUser, userID)
	}
	provider := entry.provider
	recordedSeconds := entry.activeSeconds
	reg.mu.Unlock()

	usage, err := provider.CloseSession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if h.quota != nil {
		if usage.ActiveSeconds > recordedSeconds {
			h.quota.RecordPremiumSeconds(userID, usage.ActiveSeconds-recordedSeconds)
		}
		h.quota.RecordSpendUSD(usage.CostUSD)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sessionID,
		"status":     "closed",
		"usage":      usage,
	})
}

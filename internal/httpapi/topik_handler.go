package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

type TopikStore interface {
	ListLearningPath(ctx context.Context, userID string) ([]repository.LearningUnitView, error)
	RecordTopikAttempt(ctx context.Context, attemptID string, userID string, in domain.TopikAttemptInput) error
}

type TopikHandler struct {
	store TopikStore
}

func NewTopikHandler(store TopikStore) *TopikHandler {
	return &TopikHandler{store: store}
}

func (h *TopikHandler) ListLearningPath(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	units, err := h.store.ListLearningPath(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load learning path")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"units": units})
}

func (h *TopikHandler) SubmitAttempt(w http.ResponseWriter, r *http.Request) {
	var req domain.TopikAttemptInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := domain.ValidateTopikAttempt(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	attemptID, err := auth.NewUUID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate attempt id")
		return
	}
	userID := UserIDFromContext(r.Context())
	if err := h.store.RecordTopikAttempt(r.Context(), attemptID, userID, req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record attempt")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"attempt_id":    attemptID,
		"score_percent": domain.ScorePercent(req.CorrectCount, req.TotalQuestions),
	})
}

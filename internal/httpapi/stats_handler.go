package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

type StatsStore interface {
	GetStudySummary(ctx context.Context, userID string, now time.Time) (domain.StudySummary, error)
}

type StatsHandler struct {
	store StatsStore
}

func NewStatsHandler(store StatsStore) *StatsHandler {
	return &StatsHandler{store: store}
}

func (h *StatsHandler) Summary(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	summary, err := h.store.GetStudySummary(r.Context(), userID, time.Now().UTC())
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load study stats")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

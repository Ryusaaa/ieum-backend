package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/service"
)

type createVocabRequest struct {
	Hangul       string `json:"hangul"`
	Romanization string `json:"romanization"`
	MeaningID    string `json:"meaning_id"`
	MeaningEN    string `json:"meaning_en"`
	MeaningKO    string `json:"meaning_ko"`
	TopikLevel   int    `json:"topik_level"`
	Category     string `json:"category"`
}

type syncReviewsRequest struct {
	Events []repository.ReviewEvent `json:"events"`
}

type SRSHandler struct {
	srs *service.SRSService
}

func NewSRSHandler(srs *service.SRSService) *SRSHandler {
	return &SRSHandler{srs: srs}
}

func (h *SRSHandler) ListVocab(w http.ResponseWriter, r *http.Request) {
	topikLevel := 0
	if raw := r.URL.Query().Get("topik_level"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "topik_level must be numeric")
			return
		}
		topikLevel = parsed
	}
	items, err := h.srs.ListVocab(r.Context(), topikLevel)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list vocabulary")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *SRSHandler) CreateVocab(w http.ResponseWriter, r *http.Request) {
	var req createVocabRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	userID := UserIDFromContext(r.Context())
	created, err := h.srs.CreateUserVocab(r.Context(), userID, repository.VocabItem{
		Hangul:       req.Hangul,
		Romanization: req.Romanization,
		MeaningID:    req.MeaningID,
		MeaningEN:    req.MeaningEN,
		MeaningKO:    req.MeaningKO,
		TopikLevel:   req.TopikLevel,
		Category:     req.Category,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *SRSHandler) ListDue(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	cards, err := h.srs.ListDue(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load due cards")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cards": cards})
}

func (h *SRSHandler) Sync(w http.ResponseWriter, r *http.Request) {
	var req syncReviewsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	userID := UserIDFromContext(r.Context())
	res, err := h.srs.SyncReviews(r.Context(), userID, req.Events)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

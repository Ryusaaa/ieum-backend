package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/service"
)

type updateProfileRequest struct {
	DisplayName       string              `json:"display_name"`
	TargetTopikLevel  int                 `json:"target_topik_level"`
	PreferredLanguage string              `json:"preferred_language"`
	AvatarConfig      domain.AvatarConfig `json:"avatar_config"`
}

type ProfileHandler struct {
	profiles *service.ProfileService
}

func NewProfileHandler(profiles *service.ProfileService) *ProfileHandler {
	return &ProfileHandler{profiles: profiles}
}

func (h *ProfileHandler) Get(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	profile, err := h.profiles.Get(r.Context(), userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load profile")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (h *ProfileHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req updateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	userID := UserIDFromContext(r.Context())
	updated, err := h.profiles.Update(r.Context(), domain.Profile{
		UserID:            userID,
		DisplayName:       req.DisplayName,
		TargetTopikLevel:  req.TargetTopikLevel,
		PreferredLanguage: req.PreferredLanguage,
		AvatarConfig:      req.AvatarConfig,
	})
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

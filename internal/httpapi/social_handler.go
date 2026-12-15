package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

type SocialStore interface {
	ListFriends(ctx context.Context, userID string) ([]repository.FriendView, error)
	AddFriendByUsername(ctx context.Context, friendshipID string, requesterID string, rawUsername string) (repository.FriendView, error)
	ListFeedPosts(ctx context.Context, userID string) ([]repository.FeedPostView, error)
	CreateFeedPost(ctx context.Context, postID string, authorID string, postType string, body string) (repository.FeedPostView, error)
}

type SocialHandler struct {
	store SocialStore
}

func NewSocialHandler(store SocialStore) *SocialHandler {
	return &SocialHandler{store: store}
}

func (h *SocialHandler) ListFriends(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	friends, err := h.store.ListFriends(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load friends")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"friends": friends})
}

func (h *SocialHandler) AddFriend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	friendshipID, err := auth.NewUUID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate id")
		return
	}
	userID := UserIDFromContext(r.Context())
	friend, err := h.store.AddFriendByUsername(r.Context(), friendshipID, userID, req.Username)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "username not found")
			return
		}
		if errors.Is(err, repository.ErrSelfFriend) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to add friend")
		return
	}
	writeJSON(w, http.StatusCreated, friend)
}

func (h *SocialHandler) ListFeeds(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	posts, err := h.store.ListFeedPosts(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load feeds")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"posts": posts})
}

func (h *SocialHandler) CreateFeed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PostType string `json:"post_type"`
		Body     string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	postID, err := auth.NewUUID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate id")
		return
	}
	userID := UserIDFromContext(r.Context())
	post, err := h.store.CreateFeedPost(r.Context(), postID, userID, req.PostType, req.Body)
	if err != nil {
		if errors.Is(err, repository.ErrEmptyBody) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to publish feed post")
		return
	}
	writeJSON(w, http.StatusCreated, post)
}

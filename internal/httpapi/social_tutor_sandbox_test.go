package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/tutor"
)

type memorySandboxStore struct {
	configs map[string]tutor.SandboxConfig
}

func (m *memorySandboxStore) GetTutorSandbox(_ context.Context, userID string) (tutor.SandboxConfig, error) {
	if cfg, ok := m.configs[userID]; ok {
		return cfg, nil
	}
	return tutor.DefaultSandboxConfig(), nil
}

func (m *memorySandboxStore) UpsertTutorSandbox(_ context.Context, userID string, cfg tutor.SandboxConfig) (tutor.SandboxConfig, error) {
	norm := cfg.Normalized()
	m.configs[userID] = norm
	return norm, nil
}

type memorySocialStore struct {
	friends []repository.FriendView
	posts   []repository.FeedPostView
}

func (m *memorySocialStore) ListFriends(_ context.Context, _ string) ([]repository.FriendView, error) {
	return m.friends, nil
}

func (m *memorySocialStore) AddFriendByUsername(_ context.Context, _ string, _ string, rawUsername string) (repository.FriendView, error) {
	if strings.Contains(rawUsername, "missing") {
		return repository.FriendView{}, repository.ErrNotFound
	}
	friend := repository.FriendView{
		UserID:      "friend-2",
		Username:    strings.TrimPrefix(strings.ToLower(rawUsername), "@"),
		DisplayName: "Minji",
		Level:       4,
		StreakDays:  9,
		Status:      "accepted",
	}
	m.friends = append(m.friends, friend)
	return friend, nil
}

func (m *memorySocialStore) ListFeedPosts(_ context.Context, _ string) ([]repository.FeedPostView, error) {
	return m.posts, nil
}

func (m *memorySocialStore) CreateFeedPost(_ context.Context, postID string, authorID string, postType string, body string) (repository.FeedPostView, error) {
	if strings.TrimSpace(body) == "" {
		return repository.FeedPostView{}, repository.ErrEmptyBody
	}
	post := repository.FeedPostView{
		ID:          postID,
		AuthorID:    authorID,
		Username:    "learner_1",
		DisplayName: "Learner",
		PostType:    postType,
		Body:        body,
		CreatedAt:   time.Now().UTC(),
	}
	m.posts = append([]repository.FeedPostView{post}, m.posts...)
	return post, nil
}

func TestTutorSandboxAndSocialRoutes(t *testing.T) {
	secret := "sandbox-social-secret"
	sandboxStore := &memorySandboxStore{configs: make(map[string]tutor.SandboxConfig)}
	socialStore := &memorySocialStore{}
	router := NewRouterWithDeps(RouterDeps{
		Pinger:        fakePinger{},
		TutorHandler:  NewTutorHandlerWithSandbox(tutor.FakeProvider{}, sandboxStore),
		SocialHandler: NewSocialHandler(socialStore),
		JWTSecret:     secret,
	})
	token, _ := auth.SignAccessToken("user-1", secret, 15*time.Minute, time.Now())

	putBody := `{"target_level":3,"focus_skill":"speaking","teaching_style":"exam_coach","correction_level":"detailed","custom_prompt":"Fokus TOPIK II","use_sandbox_mock":true}`
	putReq := httptest.NewRequest(http.MethodPut, "/v1/tutor/sandbox", bytes.NewBufferString(putBody))
	putReq.Header.Set("Authorization", "Bearer "+token)
	putRec := httptest.NewRecorder()
	router.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT sandbox = %d, body=%s", putRec.Code, putRec.Body.String())
	}

	prevReq := httptest.NewRequest(http.MethodPost, "/v1/tutor/sandbox/preview", bytes.NewBufferString(`{"prompt":"Latih saya","language":"id"}`))
	prevReq.Header.Set("Authorization", "Bearer "+token)
	prevRec := httptest.NewRecorder()
	router.ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK || !strings.Contains(prevRec.Body.String(), "TOPIK 3 (speaking/exam_coach)") {
		t.Fatalf("sandbox preview body = %s", prevRec.Body.String())
	}

	addReq := httptest.NewRequest(http.MethodPost, "/v1/social/friends", bytes.NewBufferString(`{"username":"@minji_kr"}`))
	addReq.Header.Set("Authorization", "Bearer "+token)
	addRec := httptest.NewRecorder()
	router.ServeHTTP(addRec, addReq)
	if addRec.Code != http.StatusCreated {
		t.Fatalf("POST friend = %d, body=%s", addRec.Code, addRec.Body.String())
	}

	feedReq := httptest.NewRequest(http.MethodPost, "/v1/social/feeds", bytes.NewBufferString(`{"post_type":"note","body":"Belajar 20 kosakata baru!"}`))
	feedReq.Header.Set("Authorization", "Bearer "+token)
	feedRec := httptest.NewRecorder()
	router.ServeHTTP(feedRec, feedReq)
	if feedRec.Code != http.StatusCreated {
		t.Fatalf("POST feed = %d, body=%s", feedRec.Code, feedRec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/v1/social/feeds", nil)
	listReq.Header.Set("Authorization", "Bearer "+token)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	var decoded map[string]any
	_ = json.Unmarshal(listRec.Body.Bytes(), &decoded)
	if listRec.Code != http.StatusOK || decoded["posts"] == nil {
		t.Fatalf("GET feeds = %d, body=%s", listRec.Code, listRec.Body.String())
	}
}

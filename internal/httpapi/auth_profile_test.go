package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/service"
)

type memoryAuthStore struct {
	users    map[string]repository.UserRecord
	profiles map[string]domain.Profile
	tokens   map[string]string
}

func newMemoryAuthStore() *memoryAuthStore {
	return &memoryAuthStore{
		users:    make(map[string]repository.UserRecord),
		profiles: make(map[string]domain.Profile),
		tokens:   make(map[string]string),
	}
}

func (m *memoryAuthStore) CreateUserWithProfile(
	_ context.Context,
	user repository.UserRecord,
	profile domain.Profile,
) (domain.Profile, error) {
	if _, exists := m.users[user.Email]; exists {
		return domain.Profile{}, repository.ErrEmailExists
	}
	m.users[user.Email] = user
	profile.Stats = domain.ProfileStats{Level: 1, Exp: 0, StreakDays: 0, LongestStreakDays: 0}
	m.profiles[user.ID] = profile
	return profile, nil
}

func (m *memoryAuthStore) FindUserByEmail(_ context.Context, email string) (repository.UserRecord, error) {
	u, ok := m.users[email]
	if !ok {
		return repository.UserRecord{}, repository.ErrNotFound
	}
	return u, nil
}

func (m *memoryAuthStore) GetProfile(_ context.Context, userID string) (domain.Profile, error) {
	p, ok := m.profiles[userID]
	if !ok {
		return domain.Profile{}, repository.ErrNotFound
	}
	return p, nil
}

func (m *memoryAuthStore) UpdateProfile(_ context.Context, profile domain.Profile) (domain.Profile, error) {
	existing, ok := m.profiles[profile.UserID]
	if !ok {
		return domain.Profile{}, repository.ErrNotFound
	}
	profile.Stats = existing.Stats
	m.profiles[profile.UserID] = profile
	return profile, nil
}

func (m *memoryAuthStore) SaveRefreshToken(_ context.Context, _ string, userID string, tokenHash string, _ time.Time) error {
	m.tokens[tokenHash] = userID
	return nil
}

func (m *memoryAuthStore) RotateRefreshToken(
	_ context.Context,
	oldHash string,
	_ string,
	newHash string,
	_ time.Time,
	_ time.Time,
) (string, error) {
	userID, ok := m.tokens[oldHash]
	if !ok {
		return "", repository.ErrTokenInvalid
	}
	delete(m.tokens, oldHash)
	m.tokens[newHash] = userID
	return userID, nil
}

func (m *memoryAuthStore) RevokeRefreshToken(_ context.Context, tokenHash string, _ time.Time) error {
	delete(m.tokens, tokenHash)
	return nil
}

func TestAuthAndProfileLifecycle(t *testing.T) {
	store := newMemoryAuthStore()
	secret := "unit-test-secret"
	authSvc := service.NewAuthService(store, secret, 15*time.Minute, 24*time.Hour)
	profileSvc := service.NewProfileService(store)
	router := NewRouter(fakePinger{}, NewAuthHandler(authSvc), NewProfileHandler(profileSvc), nil, nil, nil, nil, secret)

	regBody := `{"email":"sari@ieum.test","password":"password123","display_name":"Sari","target_topik_level":2,"preferred_language":"id"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/register", bytes.NewBufferString(regBody))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, body=%s", rec.Code, rec.Body.String())
	}

	var regResp service.AuthResult
	if err := json.NewDecoder(rec.Body).Decode(&regResp); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	if regResp.Profile.PreferredLanguage != "id" || regResp.Profile.Stats.Level != 1 {
		t.Fatalf("unexpected profile: %+v", regResp.Profile)
	}

	unauthReq := httptest.NewRequest(http.MethodGet, "/v1/profile", nil)
	unauthRec := httptest.NewRecorder()
	router.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthRec.Code)
	}

	patchBody := `{"display_name":"Sari KO","target_topik_level":3,"preferred_language":"ko","avatar_config":{"base":"default","preset":"preset_02","palette":{"background":"#26346E"}}}`
	patchReq := httptest.NewRequest(http.MethodPatch, "/v1/profile", bytes.NewBufferString(patchBody))
	patchReq.Header.Set("Authorization", "Bearer "+regResp.Tokens.AccessToken)
	patchRec := httptest.NewRecorder()
	router.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch status = %d, body=%s", patchRec.Code, patchRec.Body.String())
	}

	var updated domain.Profile
	if err := json.NewDecoder(patchRec.Body).Decode(&updated); err != nil {
		t.Fatalf("decode updated: %v", err)
	}
	if updated.PreferredLanguage != "ko" || updated.AvatarConfig.Preset != "preset_02" {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}

	badPatch := `{"display_name":"Sari","target_topik_level":3,"preferred_language":"ko","avatar_config":{"base":"default","preset":"invalid_preset","palette":{}}}`
	badReq := httptest.NewRequest(http.MethodPatch, "/v1/profile", bytes.NewBufferString(badPatch))
	badReq.Header.Set("Authorization", "Bearer "+regResp.Tokens.AccessToken)
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid avatar preset, got %d", badRec.Code)
	}
}

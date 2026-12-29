package httpapi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/service"
)

type memoryGoogleAuthStore struct {
	mu         sync.Mutex
	usersByID  map[string]repository.UserRecord
	usersEmail map[string]repository.UserRecord
	profiles   map[string]domain.Profile
	identities map[string]string
	refresh    map[string]string
}

func newMemoryGoogleAuthStore() *memoryGoogleAuthStore {
	return &memoryGoogleAuthStore{
		usersByID:  make(map[string]repository.UserRecord),
		usersEmail: make(map[string]repository.UserRecord),
		profiles:   make(map[string]domain.Profile),
		identities: make(map[string]string),
		refresh:    make(map[string]string),
	}
}

func (m *memoryGoogleAuthStore) CreateUserWithProfile(
	_ context.Context,
	user repository.UserRecord,
	profile domain.Profile,
) (domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.usersEmail[user.Email]; exists {
		return domain.Profile{}, repository.ErrEmailExists
	}
	m.usersByID[user.ID] = user
	m.usersEmail[user.Email] = user
	m.profiles[user.ID] = profile
	return profile, nil
}

func (m *memoryGoogleAuthStore) FindUserByEmail(_ context.Context, email string) (repository.UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersEmail[email]
	if !ok {
		return repository.UserRecord{}, repository.ErrNotFound
	}
	return u, nil
}

func (m *memoryGoogleAuthStore) GetProfile(_ context.Context, userID string) (domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.profiles[userID]
	if !ok {
		return domain.Profile{}, repository.ErrNotFound
	}
	return p, nil
}

func (m *memoryGoogleAuthStore) UpdateProfile(_ context.Context, profile domain.Profile) (domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.profiles[profile.UserID] = profile
	return profile, nil
}

func (m *memoryGoogleAuthStore) SaveRefreshToken(_ context.Context, _ string, userID string, tokenHash string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh[tokenHash] = userID
	return nil
}

func (m *memoryGoogleAuthStore) RotateRefreshToken(_ context.Context, oldHash string, _ string, newHash string, _ time.Time, _ time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	uid, ok := m.refresh[oldHash]
	if !ok {
		return "", repository.ErrTokenInvalid
	}
	delete(m.refresh, oldHash)
	m.refresh[newHash] = uid
	return uid, nil
}

func (m *memoryGoogleAuthStore) RevokeRefreshToken(_ context.Context, tokenHash string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.refresh, tokenHash)
	return nil
}

func (m *memoryGoogleAuthStore) FindUserByAuthIdentity(_ context.Context, provider string, subject string) (repository.UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	uid, ok := m.identities[provider+":"+subject]
	if !ok {
		return repository.UserRecord{}, repository.ErrNotFound
	}
	u, ok := m.usersByID[uid]
	if !ok {
		return repository.UserRecord{}, repository.ErrNotFound
	}
	return u, nil
}

func (m *memoryGoogleAuthStore) LinkAuthIdentity(_ context.Context, provider string, subject string, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.identities[provider+":"+subject] = userID
	return nil
}

func (m *memoryGoogleAuthStore) CreateGoogleUserWithProfile(
	_ context.Context,
	user repository.UserRecord,
	profile domain.Profile,
	subject string,
) (domain.Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.usersEmail[user.Email]; exists {
		return domain.Profile{}, repository.ErrEmailExists
	}
	m.usersByID[user.ID] = user
	m.usersEmail[user.Email] = user
	m.profiles[user.ID] = profile
	m.identities["google:"+subject] = user.ID
	return profile, nil
}

type rsaTestVerifier struct {
	keys     map[string]*rsa.PublicKey
	clientID string
	now      time.Time
}

func (v rsaTestVerifier) Verify(_ context.Context, idToken string) (auth.GoogleClaims, error) {
	return auth.VerifyGoogleRS256JWT(idToken, v.keys, v.clientID, v.now)
}

func signTestGoogleJWT(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	headerBytes, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payloadBytes, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestGoogleAuthVerificationCollisionAndLink(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	clientID := "web-client-id.apps.googleusercontent.com"
	verifier := rsaTestVerifier{
		keys:     map[string]*rsa.PublicKey{"kid-1": &priv.PublicKey},
		clientID: clientID,
		now:      now,
	}

	store := newMemoryGoogleAuthStore()
	authSvc := service.NewAuthService(store, "jwt-secret", time.Hour, 24*time.Hour)
	authSvc.EnableGoogleAuth(verifier, store)
	router := NewRouterWithDeps(RouterDeps{
		AuthHandler: NewAuthHandler(authSvc),
		JWTSecret:   "jwt-secret",
	})

	expiredJWT := signTestGoogleJWT(t, priv, "kid-1", map[string]any{
		"sub": "sub-exp", "email": "exp@example.com", "email_verified": true,
		"aud": clientID, "iss": "https://accounts.google.com", "exp": now.Add(-time.Minute).Unix(),
	})
	recExp := httptest.NewRecorder()
	router.ServeHTTP(recExp, httptest.NewRequest(http.MethodPost, "/v1/auth/google", strings.NewReader(`{"id_token":"`+expiredJWT+`"}`)))
	if recExp.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired token, got %d", recExp.Code)
	}

	wrongAudJWT := signTestGoogleJWT(t, priv, "kid-1", map[string]any{
		"sub": "sub-aud", "email": "aud@example.com", "email_verified": true,
		"aud": "wrong-client", "iss": "https://accounts.google.com", "exp": now.Add(time.Hour).Unix(),
	})
	recAud := httptest.NewRecorder()
	router.ServeHTTP(recAud, httptest.NewRequest(http.MethodPost, "/v1/auth/google", strings.NewReader(`{"id_token":"`+wrongAudJWT+`"}`)))
	if recAud.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong aud, got %d", recAud.Code)
	}

	newUserJWT := signTestGoogleJWT(t, priv, "kid-1", map[string]any{
		"sub": "sub-new", "email": "googleuser@example.com", "name": "Google Learner", "email_verified": true,
		"aud": clientID, "iss": "accounts.google.com", "exp": now.Add(time.Hour).Unix(),
	})
	recNew := httptest.NewRecorder()
	router.ServeHTTP(recNew, httptest.NewRequest(http.MethodPost, "/v1/auth/google", strings.NewReader(`{"id_token":"`+newUserJWT+`"}`)))
	if recNew.Code != http.StatusOK || !strings.Contains(recNew.Body.String(), `"access_token"`) {
		t.Fatalf("expected 200 for new Google user, got %d %s", recNew.Code, recNew.Body.String())
	}

	pwdLoginRec := httptest.NewRecorder()
	router.ServeHTTP(pwdLoginRec, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"googleuser@example.com","password":"any"}`)))
	if pwdLoginRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on password login for Google-only user, got %d", pwdLoginRec.Code)
	}

	regRec := httptest.NewRecorder()
	router.ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader(`{"email":"existing@example.com","password":"secret123","display_name":"Existing"}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register failed: %d", regRec.Code)
	}

	collisionJWT := signTestGoogleJWT(t, priv, "kid-1", map[string]any{
		"sub": "sub-existing", "email": "existing@example.com", "email_verified": true,
		"aud": clientID, "iss": "https://accounts.google.com", "exp": now.Add(time.Hour).Unix(),
	})
	recCollision := httptest.NewRecorder()
	router.ServeHTTP(recCollision, httptest.NewRequest(http.MethodPost, "/v1/auth/google", strings.NewReader(`{"id_token":"`+collisionJWT+`"}`)))
	if recCollision.Code != http.StatusConflict || !strings.Contains(recCollision.Body.String(), "link_required") {
		t.Fatalf("expected 409 link_required, got %d %s", recCollision.Code, recCollision.Body.String())
	}

	recLinkBad := httptest.NewRecorder()
	router.ServeHTTP(recLinkBad, httptest.NewRequest(http.MethodPost, "/v1/auth/google/link", strings.NewReader(`{"id_token":"`+collisionJWT+`","password":"wrong"}`)))
	if recLinkBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong link password, got %d", recLinkBad.Code)
	}

	recLinkOK := httptest.NewRecorder()
	router.ServeHTTP(recLinkOK, httptest.NewRequest(http.MethodPost, "/v1/auth/google/link", strings.NewReader(`{"id_token":"`+collisionJWT+`","password":"secret123"}`)))
	if recLinkOK.Code != http.StatusOK || !strings.Contains(recLinkOK.Body.String(), `"access_token"`) {
		t.Fatalf("expected 200 on valid link, got %d %s", recLinkOK.Code, recLinkOK.Body.String())
	}

	recAfterLink := httptest.NewRecorder()
	router.ServeHTTP(recAfterLink, httptest.NewRequest(http.MethodPost, "/v1/auth/google", strings.NewReader(`{"id_token":"`+collisionJWT+`"}`)))
	if recAfterLink.Code != http.StatusOK {
		t.Fatalf("expected 200 after link, got %d", recAfterLink.Code)
	}
}

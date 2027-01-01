package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

var (
	ErrInvalidCredentials  = errors.New("invalid email or password")
	ErrInvalidEmail        = errors.New("valid email is required")
	ErrGoogleLinkRequired  = errors.New("link_required")
	ErrGoogleNotConfigured = errors.New("google sign-in not configured")
)

type GoogleIdentityStore interface {
	FindUserByAuthIdentity(ctx context.Context, provider string, subject string) (repository.UserRecord, error)
	LinkAuthIdentity(ctx context.Context, provider string, subject string, userID string) error
	CreateGoogleUserWithProfile(ctx context.Context, user repository.UserRecord, profile domain.Profile, subject string) (domain.Profile, error)
}

type AuthStore interface {
	CreateUserWithProfile(ctx context.Context, user repository.UserRecord, profile domain.Profile) (domain.Profile, error)
	FindUserByEmail(ctx context.Context, email string) (repository.UserRecord, error)
	GetProfile(ctx context.Context, userID string) (domain.Profile, error)
	UpdateProfile(ctx context.Context, profile domain.Profile) (domain.Profile, error)
	SaveRefreshToken(ctx context.Context, id string, userID string, tokenHash string, expiresAt time.Time) error
	RotateRefreshToken(ctx context.Context, oldHash string, newID string, newHash string, newExpiresAt time.Time, now time.Time) (string, error)
	RevokeRefreshToken(ctx context.Context, tokenHash string, now time.Time) error
}

type RegisterInput struct {
	Email             string
	Password          string
	DisplayName       string
	TargetTopikLevel  int
	PreferredLanguage string
}

type AuthTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type AuthResult struct {
	Tokens  AuthTokens     `json:"tokens"`
	Profile domain.Profile `json:"profile"`
}

type AuthService struct {
	store          AuthStore
	googleVerifier auth.GoogleTokenVerifier
	googleStore    GoogleIdentityStore
	jwtSecret      string
	accessTTL      time.Duration
	refreshTTL     time.Duration
	now            func() time.Time
}

func NewAuthService(
	store AuthStore,
	jwtSecret string,
	accessTTL time.Duration,
	refreshTTL time.Duration,
) *AuthService {
	return &AuthService{
		store:      store,
		jwtSecret:  jwtSecret,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		now:        time.Now,
	}
}

func (s *AuthService) EnableGoogleAuth(
	verifier auth.GoogleTokenVerifier,
	identityStore GoogleIdentityStore,
) {
	s.googleVerifier = verifier
	s.googleStore = identityStore
}

func (s *AuthService) Register(ctx context.Context, in RegisterInput) (AuthResult, error) {
	email := strings.TrimSpace(strings.ToLower(in.Email))
	if !strings.Contains(email, "@") {
		return AuthResult{}, ErrInvalidEmail
	}
	lang := in.PreferredLanguage
	if lang == "" {
		lang = "id"
	}
	topik := in.TargetTopikLevel
	if topik == 0 {
		topik = 1
	}
	avatar := domain.DefaultAvatarConfig()
	if err := domain.ValidateProfileInput(in.DisplayName, topik, lang, avatar); err != nil {
		return AuthResult{}, err
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return AuthResult{}, err
	}
	userID, err := auth.NewUUID()
	if err != nil {
		return AuthResult{}, err
	}
	shortID := strings.ReplaceAll(userID, "-", "")
	if len(shortID) > 4 {
		shortID = shortID[:4]
	}
	baseHandle := domain.NormalizeUsername(strings.Split(email, "@")[0])
	username := baseHandle + "_" + shortID
	profile, err := s.store.CreateUserWithProfile(
		ctx,
		repository.UserRecord{ID: userID, Email: email, PasswordHash: hash},
		domain.Profile{
			UserID:            userID,
			Username:          username,
			DisplayName:       strings.TrimSpace(in.DisplayName),
			TargetTopikLevel:  topik,
			PreferredLanguage: lang,
			AvatarConfig:      avatar,
		},
	)
	if err != nil {
		return AuthResult{}, err
	}
	tokens, err := s.issueTokens(ctx, userID)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{Tokens: tokens, Profile: profile}, nil
}

func (s *AuthService) Login(ctx context.Context, email string, password string) (AuthResult, error) {
	normalized := strings.TrimSpace(strings.ToLower(email))
	user, err := s.store.FindUserByEmail(ctx, normalized)
	if err != nil {
		return AuthResult{}, ErrInvalidCredentials
	}
	if strings.TrimSpace(user.PasswordHash) == "" || !auth.VerifyPassword(password, user.PasswordHash) {
		return AuthResult{}, ErrInvalidCredentials
	}
	profile, err := s.store.GetProfile(ctx, user.ID)
	if err != nil {
		return AuthResult{}, err
	}
	tokens, err := s.issueTokens(ctx, user.ID)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{Tokens: tokens, Profile: profile}, nil
}

func (s *AuthService) LoginWithGoogle(ctx context.Context, idToken string) (AuthResult, error) {
	if s.googleVerifier == nil || s.googleStore == nil {
		return AuthResult{}, ErrGoogleNotConfigured
	}
	claims, err := s.googleVerifier.Verify(ctx, idToken)
	if err != nil {
		return AuthResult{}, err
	}

	if existing, err := s.googleStore.FindUserByAuthIdentity(ctx, "google", claims.Subject); err == nil {
		profile, err := s.store.GetProfile(ctx, existing.ID)
		if err != nil {
			return AuthResult{}, err
		}
		tokens, err := s.issueTokens(ctx, existing.ID)
		if err != nil {
			return AuthResult{}, err
		}
		return AuthResult{Tokens: tokens, Profile: profile}, nil
	} else if !errors.Is(err, repository.ErrNotFound) {
		return AuthResult{}, err
	}

	if _, err := s.store.FindUserByEmail(ctx, claims.Email); err == nil {
		return AuthResult{}, ErrGoogleLinkRequired
	} else if !errors.Is(err, repository.ErrNotFound) {
		return AuthResult{}, err
	}

	if !claims.EmailVerified {
		return AuthResult{}, auth.ErrGoogleEmailUnverified
	}

	userID, err := auth.NewUUID()
	if err != nil {
		return AuthResult{}, err
	}
	displayName := claims.Name
	if displayName == "" {
		displayName = strings.Split(claims.Email, "@")[0]
	}
	shortID := strings.ReplaceAll(userID, "-", "")
	if len(shortID) > 4 {
		shortID = shortID[:4]
	}
	username := domain.NormalizeUsername(strings.Split(claims.Email, "@")[0]) + "_" + shortID
	avatar := domain.DefaultAvatarConfig()

	profile, err := s.googleStore.CreateGoogleUserWithProfile(
		ctx,
		repository.UserRecord{ID: userID, Email: claims.Email},
		domain.Profile{
			UserID:            userID,
			Username:          username,
			DisplayName:       displayName,
			TargetTopikLevel:  1,
			PreferredLanguage: "id",
			AvatarConfig:      avatar,
		},
		claims.Subject,
	)
	if err != nil {
		return AuthResult{}, err
	}
	tokens, err := s.issueTokens(ctx, userID)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{Tokens: tokens, Profile: profile}, nil
}

func (s *AuthService) LinkGoogleAccount(
	ctx context.Context,
	idToken string,
	password string,
) (AuthResult, error) {
	if s.googleVerifier == nil || s.googleStore == nil {
		return AuthResult{}, ErrGoogleNotConfigured
	}
	claims, err := s.googleVerifier.Verify(ctx, idToken)
	if err != nil {
		return AuthResult{}, err
	}
	user, err := s.store.FindUserByEmail(ctx, claims.Email)
	if err != nil {
		return AuthResult{}, ErrInvalidCredentials
	}
	if strings.TrimSpace(user.PasswordHash) == "" || !auth.VerifyPassword(password, user.PasswordHash) {
		return AuthResult{}, ErrInvalidCredentials
	}
	if err := s.googleStore.LinkAuthIdentity(ctx, "google", claims.Subject, user.ID); err != nil {
		return AuthResult{}, err
	}
	profile, err := s.store.GetProfile(ctx, user.ID)
	if err != nil {
		return AuthResult{}, err
	}
	tokens, err := s.issueTokens(ctx, user.ID)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{Tokens: tokens, Profile: profile}, nil
}

func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (AuthTokens, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return AuthTokens{}, repository.ErrTokenInvalid
	}
	now := s.now()
	newRefresh, newHash, err := auth.NewOpaqueToken()
	if err != nil {
		return AuthTokens{}, err
	}
	tokenID, err := auth.NewUUID()
	if err != nil {
		return AuthTokens{}, err
	}
	userID, err := s.store.RotateRefreshToken(
		ctx,
		auth.HashToken(refreshToken),
		tokenID,
		newHash,
		now.Add(s.refreshTTL),
		now,
	)
	if err != nil {
		return AuthTokens{}, err
	}
	access, err := auth.SignAccessToken(userID, s.jwtSecret, s.accessTTL, now)
	if err != nil {
		return AuthTokens{}, err
	}
	return AuthTokens{AccessToken: access, RefreshToken: newRefresh}, nil
}

func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	if strings.TrimSpace(refreshToken) == "" {
		return nil
	}
	return s.store.RevokeRefreshToken(ctx, auth.HashToken(refreshToken), s.now())
}

func (s *AuthService) issueTokens(ctx context.Context, userID string) (AuthTokens, error) {
	now := s.now()
	access, err := auth.SignAccessToken(userID, s.jwtSecret, s.accessTTL, now)
	if err != nil {
		return AuthTokens{}, err
	}
	refresh, refreshHash, err := auth.NewOpaqueToken()
	if err != nil {
		return AuthTokens{}, err
	}
	tokenID, err := auth.NewUUID()
	if err != nil {
		return AuthTokens{}, err
	}
	if err := s.store.SaveRefreshToken(ctx, tokenID, userID, refreshHash, now.Add(s.refreshTTL)); err != nil {
		return AuthTokens{}, err
	}
	return AuthTokens{AccessToken: access, RefreshToken: refresh}, nil
}

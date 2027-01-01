package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const googleJWKSCertsURL = "https://www.googleapis.com/oauth2/v3/certs"

var (
	ErrGoogleTokenInvalid     = errors.New("invalid google id token")
	ErrGoogleTokenExpired     = errors.New("google id token expired")
	ErrGoogleAudienceMismatch = errors.New("google id token audience mismatch")
	ErrGoogleIssuerInvalid    = errors.New("google id token issuer invalid")
	ErrGoogleEmailUnverified  = errors.New("google email is not verified")
)

type GoogleClaims struct {
	Subject       string
	Email         string
	Name          string
	EmailVerified bool
	Audience      string
	Issuer        string
	ExpiresAt     time.Time
}

type GoogleTokenVerifier interface {
	Verify(ctx context.Context, idToken string) (GoogleClaims, error)
}

type JWKSGoogleVerifier struct {
	ClientID string
	CertsURL string
	HTTP     *http.Client
	Now      func() time.Time

	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	expiresAt time.Time
}

func NewJWKSGoogleVerifier(clientID string) *JWKSGoogleVerifier {
	return &JWKSGoogleVerifier{
		ClientID: strings.TrimSpace(clientID),
		CertsURL: googleJWKSCertsURL,
		HTTP:     &http.Client{Timeout: 8 * time.Second},
		Now:      time.Now,
	}
}

func (v *JWKSGoogleVerifier) Verify(ctx context.Context, idToken string) (GoogleClaims, error) {
	keys, err := v.getKeys(ctx, false)
	if err != nil {
		return GoogleClaims{}, err
	}
	nowFn := v.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	claims, err := VerifyGoogleRS256JWT(idToken, keys, v.ClientID, nowFn())
	if errors.Is(err, ErrGoogleTokenInvalid) {
		freshKeys, refreshErr := v.getKeys(ctx, true)
		if refreshErr == nil {
			return VerifyGoogleRS256JWT(idToken, freshKeys, v.ClientID, nowFn())
		}
	}
	return claims, err
}

func (v *JWKSGoogleVerifier) getKeys(ctx context.Context, forceRefresh bool) (map[string]*rsa.PublicKey, error) {
	nowFn := v.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	if !forceRefresh {
		v.mu.RLock()
		if len(v.keys) > 0 && now.Before(v.expiresAt) {
			copied := v.keys
			v.mu.RUnlock()
			return copied, nil
		}
		v.mu.RUnlock()
	}

	url := v.CertsURL
	if url == "" {
		url = googleJWKSCertsURL
	}
	httpClient := v.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrGoogleTokenInvalid
	}

	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return nil, err
	}

	parsed := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.Kid == "" || k.N == "" || k.E == "" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		eVal := 0
		for _, b := range eBytes {
			eVal = (eVal << 8) | int(b)
		}
		if eVal <= 0 {
			continue
		}
		parsed[k.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eVal,
		}
	}
	if len(parsed) == 0 {
		return nil, ErrGoogleTokenInvalid
	}

	v.mu.Lock()
	v.keys = parsed
	v.expiresAt = now.Add(time.Hour)
	v.mu.Unlock()
	return parsed, nil
}

func VerifyGoogleRS256JWT(
	idToken string,
	keys map[string]*rsa.PublicKey,
	clientID string,
	now time.Time,
) (GoogleClaims, error) {
	parts := strings.Split(strings.TrimSpace(idToken), ".")
	if len(parts) != 3 {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "RS256" {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}

	pubKey := keys[header.Kid]
	if pubKey == nil {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}
	var rawClaims struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		Name          string `json:"name"`
		EmailVerified bool   `json:"email_verified"`
		Aud           string `json:"aud"`
		Iss           string `json:"iss"`
		Exp           int64  `json:"exp"`
	}
	if err := json.Unmarshal(payloadBytes, &rawClaims); err != nil {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}

	if rawClaims.Iss != "https://accounts.google.com" && rawClaims.Iss != "accounts.google.com" {
		return GoogleClaims{}, ErrGoogleIssuerInvalid
	}
	if strings.TrimSpace(clientID) != "" && rawClaims.Aud != clientID {
		return GoogleClaims{}, ErrGoogleAudienceMismatch
	}
	expiresAt := time.Unix(rawClaims.Exp, 0).UTC()
	if rawClaims.Exp <= 0 || !expiresAt.After(now.UTC()) {
		return GoogleClaims{}, ErrGoogleTokenExpired
	}
	if strings.TrimSpace(rawClaims.Sub) == "" || strings.TrimSpace(rawClaims.Email) == "" {
		return GoogleClaims{}, ErrGoogleTokenInvalid
	}

	return GoogleClaims{
		Subject:       strings.TrimSpace(rawClaims.Sub),
		Email:         strings.TrimSpace(strings.ToLower(rawClaims.Email)),
		Name:          strings.TrimSpace(rawClaims.Name),
		EmailVerified: rawClaims.EmailVerified,
		Audience:      rawClaims.Aud,
		Issuer:        rawClaims.Iss,
		ExpiresAt:     expiresAt,
	}, nil
}

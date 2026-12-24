package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPort                   = "8080"
	defaultDevJWTSecret           = "ieum-local-dev-secret-change-in-prod"
	defaultAccessTTL              = 15 * time.Minute
	defaultRefreshTTL             = 30 * 24 * time.Hour
	defaultShutdownTimeout        = 10 * time.Second
	defaultReadTimeout            = 10 * time.Second
	defaultWriteTimeout           = 30 * time.Second
	defaultContentRateLimitPerMin = 60
)

type Config struct {
	Env                    string
	Port                   string
	DatabaseURL            string
	JWTSecret              string
	AccessTTL              time.Duration
	RefreshTTL             time.Duration
	ShutdownTimeout        time.Duration
	ReadTimeout            time.Duration
	WriteTimeout           time.Duration
	ContentAllowedUserIDs  map[string]struct{}
	ContentRateLimitPerMin int
}

func Load() (Config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = os.Getenv("PORT")
	}
	if port == "" {
		port = defaultPort
	}
	if _, err := strconv.Atoi(port); err != nil {
		return Config{}, errors.New("APP_PORT must be numeric")
	}
	env := os.Getenv("APP_ENV")
	if env == "" {
		env = "development"
	}
	jwtSecret := os.Getenv("JWT_ACCESS_SECRET")
	if jwtSecret == "" {
		if env == "production" {
			return Config{}, errors.New("JWT_ACCESS_SECRET is required in production")
		}
		jwtSecret = defaultDevJWTSecret
	}
	rateLimitPerMin, err := parsePositiveIntEnv("CONTENT_RATE_LIMIT_PER_MIN", defaultContentRateLimitPerMin)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Env:                    env,
		Port:                   port,
		DatabaseURL:            databaseURL,
		JWTSecret:              jwtSecret,
		AccessTTL:              defaultAccessTTL,
		RefreshTTL:             defaultRefreshTTL,
		ShutdownTimeout:        defaultShutdownTimeout,
		ReadTimeout:            defaultReadTimeout,
		WriteTimeout:           defaultWriteTimeout,
		ContentAllowedUserIDs:  parseCSVSet(os.Getenv("CONTENT_ALLOWED_USER_IDS")),
		ContentRateLimitPerMin: rateLimitPerMin,
	}, nil
}

func parseCSVSet(raw string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			set[trimmed] = struct{}{}
		}
	}
	return set
}

func parsePositiveIntEnv(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val <= 0 {
		return 0, errors.New(key + " must be a positive integer")
	}
	return val, nil
}

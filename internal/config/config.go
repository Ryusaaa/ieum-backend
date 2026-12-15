package config

import (
	"errors"
	"os"
	"strconv"
	"time"
)

const (
	defaultPort            = "8080"
	defaultDevJWTSecret    = "ieum-local-dev-secret-change-in-prod"
	defaultAccessTTL       = 15 * time.Minute
	defaultRefreshTTL      = 30 * 24 * time.Hour
	defaultShutdownTimeout = 10 * time.Second
	defaultReadTimeout     = 10 * time.Second
	defaultWriteTimeout    = 30 * time.Second
)

type Config struct {
	Env             string
	Port            string
	DatabaseURL     string
	JWTSecret       string
	AccessTTL       time.Duration
	RefreshTTL      time.Duration
	ShutdownTimeout time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
}

func Load() (Config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	port := os.Getenv("APP_PORT")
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
	return Config{
		Env:             env,
		Port:            port,
		DatabaseURL:     databaseURL,
		JWTSecret:       jwtSecret,
		AccessTTL:       defaultAccessTTL,
		RefreshTTL:      defaultRefreshTTL,
		ShutdownTimeout: defaultShutdownTimeout,
		ReadTimeout:     defaultReadTimeout,
		WriteTimeout:    defaultWriteTimeout,
	}, nil
}

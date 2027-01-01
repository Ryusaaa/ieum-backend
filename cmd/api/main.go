package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/config"
	"github.com/Ryusaaa/ieum-backend/internal/database"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/httpapi"
	"github.com/Ryusaaa/ieum-backend/internal/migrate"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/service"
	"github.com/Ryusaaa/ieum-backend/internal/tutor"
	"github.com/Ryusaaa/ieum-backend/migrations"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("server exited: %v", err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.OpenPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := migrate.ApplyUp(ctx, pool, migrations.Files, "."); err != nil {
		return err
	}

	store := repository.NewPostgresStore(pool)
	authService := service.NewAuthService(store, cfg.JWTSecret, cfg.AccessTTL, cfg.RefreshTTL)
	if googleClientID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")); googleClientID != "" {
		authService.EnableGoogleAuth(auth.NewJWKSGoogleVerifier(googleClientID), store)
	}
	profileService := service.NewProfileService(store)
	srsService := service.NewSRSService(store, domain.SM2Scheduler{})
	var tutorProvider tutor.Provider = tutor.FakeProvider{}
	if os.Getenv("AI_PROVIDER") == "agnes" {
		tutorProvider = tutor.NewAgnesProvider(
			os.Getenv("AI_API_KEY"),
			os.Getenv("AI_BASE_URL"),
			os.Getenv("AI_MODEL"),
		)
	}
	tutorRouter := tutor.NewEnvRouter(tutorProvider)
	tutorQuota := tutor.NewQuotaTracker(tutor.LoadQuotaConfigFromEnv())
	socialHub := httpapi.NewSocialHub()
	importHandler := httpapi.NewImportHandler(store, cfg.ContentAllowedUserIDs, cfg.ContentRateLimitPerMin)
	defer importHandler.Close()
	router := httpapi.NewRouterWithDeps(httpapi.RouterDeps{
		Pinger:         pool,
		AuthHandler:    httpapi.NewAuthHandler(authService),
		ProfileHandler: httpapi.NewProfileHandler(profileService),
		SRSHandler:     httpapi.NewSRSHandler(srsService),
		TopikHandler:   httpapi.NewTopikHandler(store),
		TutorHandler:   httpapi.NewTutorHandlerWithRouter(tutorRouter, store, tutorQuota),
		StatsHandler:   httpapi.NewStatsHandler(store),
		SocialHandler:  httpapi.NewSocialHandlerWithHub(store, socialHub, cfg.JWTSecret),
		ContentHandler: httpapi.NewContentHandler(store, cfg.ContentAllowedUserIDs, cfg.ContentRateLimitPerMin),
		ImportHandler:  importHandler,
		JWTSecret:      cfg.JWTSecret,
	})

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      router,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		err := server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

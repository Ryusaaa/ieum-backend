package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func NewRouter(
	pinger DBPinger,
	authHandler *AuthHandler,
	profileHandler *ProfileHandler,
	srsHandler *SRSHandler,
	topikHandler *TopikHandler,
	tutorHandler *TutorHandler,
	statsHandler *StatsHandler,
	jwtSecret string,
) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Route("/v1", func(v1 chi.Router) {
		v1.Get("/health", NewHealthHandler(pinger))
		if authHandler != nil {
			v1.Post("/auth/register", authHandler.Register)
			v1.Post("/auth/login", authHandler.Login)
			v1.Post("/auth/refresh", authHandler.Refresh)
			v1.Post("/auth/logout", authHandler.Logout)
		}
		if srsHandler != nil {
			v1.Get("/vocab", srsHandler.ListVocab)
		}
		v1.Group(func(protected chi.Router) {
			protected.Use(RequireAuth(jwtSecret))
			if profileHandler != nil {
				protected.Get("/profile", profileHandler.Get)
				protected.Patch("/profile", profileHandler.Update)
			}
			if srsHandler != nil {
				protected.Post("/vocab", srsHandler.CreateVocab)
				protected.Get("/srs/due", srsHandler.ListDue)
				protected.Post("/srs/sync", srsHandler.Sync)
			}
			if topikHandler != nil {
				protected.Get("/learning-path", topikHandler.ListLearningPath)
				protected.Post("/topik/attempts", topikHandler.SubmitAttempt)
			}
			if tutorHandler != nil {
				protected.Post("/tutor/stream", tutorHandler.Stream)
			}
			if statsHandler != nil {
				protected.Get("/stats/summary", statsHandler.Summary)
			}
		})
	})
	return r
}

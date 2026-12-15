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
		if profileHandler != nil {
			v1.Group(func(protected chi.Router) {
				protected.Use(RequireAuth(jwtSecret))
				protected.Get("/profile", profileHandler.Get)
				protected.Patch("/profile", profileHandler.Update)
			})
		}
	})
	return r
}

package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type RouterDeps struct {
	Pinger         DBPinger
	AuthHandler    *AuthHandler
	ProfileHandler *ProfileHandler
	SRSHandler     *SRSHandler
	TopikHandler   *TopikHandler
	TutorHandler   *TutorHandler
	StatsHandler   *StatsHandler
	SocialHandler  *SocialHandler
	ContentHandler *ContentHandler
	ImportHandler  *ImportHandler
	JWTSecret      string
}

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
	return NewRouterWithDeps(RouterDeps{
		Pinger:         pinger,
		AuthHandler:    authHandler,
		ProfileHandler: profileHandler,
		SRSHandler:     srsHandler,
		TopikHandler:   topikHandler,
		TutorHandler:   tutorHandler,
		StatsHandler:   statsHandler,
		JWTSecret:      jwtSecret,
	})
}

func NewRouterWithDeps(deps RouterDeps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Get("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": "ieum-api",
		})
	})
	r.Route("/v1", func(v1 chi.Router) {
		v1.Get("/health", NewHealthHandler(deps.Pinger))
		if deps.AuthHandler != nil {
			v1.Post("/auth/register", deps.AuthHandler.Register)
			v1.Post("/auth/login", deps.AuthHandler.Login)
			v1.Post("/auth/refresh", deps.AuthHandler.Refresh)
			v1.Post("/auth/logout", deps.AuthHandler.Logout)
			v1.Post("/auth/google", deps.AuthHandler.GoogleLogin)
			v1.Post("/auth/google/link", deps.AuthHandler.GoogleLink)
		}
		if deps.SRSHandler != nil {
			v1.Get("/vocab", deps.SRSHandler.ListVocab)
		}
		if deps.SocialHandler != nil {
			v1.Get("/social/ws", deps.SocialHandler.ServeWS)
		}
		v1.Group(func(protected chi.Router) {
			protected.Use(RequireAuth(deps.JWTSecret))
			if deps.ProfileHandler != nil {
				protected.Get("/profile", deps.ProfileHandler.Get)
				protected.Patch("/profile", deps.ProfileHandler.Update)
			}
			if deps.SRSHandler != nil {
				protected.Post("/vocab", deps.SRSHandler.CreateVocab)
				protected.Get("/srs/due", deps.SRSHandler.ListDue)
				protected.Post("/srs/sync", deps.SRSHandler.Sync)
			}
			if deps.TopikHandler != nil {
				protected.Get("/learning-path", deps.TopikHandler.ListLearningPath)
				protected.Post("/topik/attempts", deps.TopikHandler.SubmitAttempt)
			}
			if deps.TutorHandler != nil {
				protected.Post("/tutor/stream", deps.TutorHandler.Stream)
				protected.Post("/tutor/turns", deps.TutorHandler.Turns)
				protected.Get("/tutor/quota", deps.TutorHandler.GetQuota)
				protected.Post("/tutor/voice/sessions", deps.TutorHandler.CreateVoiceSession)
				protected.Post("/tutor/voice/sessions/{id}/events", deps.TutorHandler.RecordVoiceSessionEvent)
				protected.Delete("/tutor/voice/sessions/{id}", deps.TutorHandler.CloseVoiceSession)
				protected.Get("/tutor/sandbox", deps.TutorHandler.GetSandbox)
				protected.Put("/tutor/sandbox", deps.TutorHandler.UpdateSandbox)
				protected.Post("/tutor/sandbox/preview", deps.TutorHandler.PreviewSandbox)
			}
			if deps.StatsHandler != nil {
				protected.Get("/stats/summary", deps.StatsHandler.Summary)
			}
			if deps.SocialHandler != nil {
				protected.Get("/social/friends", deps.SocialHandler.ListFriends)
				protected.Post("/social/friends", deps.SocialHandler.AddFriend)
				protected.Post("/social/friends/respond", deps.SocialHandler.RespondFriend)
				protected.Get("/social/feeds", deps.SocialHandler.ListFeeds)
				protected.Post("/social/feeds", deps.SocialHandler.CreateFeed)
			}
			if deps.ContentHandler != nil {
				protected.Get("/content/books", deps.ContentHandler.ListBooks)
				protected.Get("/content/books/{slug}", deps.ContentHandler.GetBook)
				protected.Get("/content/books/{slug}/items", deps.ContentHandler.ListBookItems)
			}
			if deps.ImportHandler != nil {
				protected.Get("/content/imports", deps.ImportHandler.ListImports)
				protected.Post("/content/imports", deps.ImportHandler.CreateImport)
				protected.Get("/content/imports/{id}", deps.ImportHandler.GetImport)
				protected.Get("/content/imports/{id}/review", deps.ImportHandler.ListReviewItems)
				protected.Patch("/content/imports/{id}/items/{item_key}", deps.ImportHandler.PatchReviewItem)
				protected.Post("/content/imports/{id}/publish", deps.ImportHandler.PublishImport)
				protected.Delete("/content/imports/{id}", deps.ImportHandler.CancelImport)
			}
		})
	})
	return r
}

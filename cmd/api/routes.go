package main

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
	"realworldgo.rasc.ch/internal/config"
	"realworldgo.rasc.ch/internal/response"
)

func (app *application) readiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := app.database.PingContext(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *application) routes() http.Handler {
	mux := chi.NewRouter()

	mux.NotFound(response.NotFound)
	mux.MethodNotAllowed(response.MethodNotAllowed)

	// Middleware
	// Accept forwarded addresses only from explicitly trusted reverse proxies.
	if len(app.config.HTTP.TrustedProxyCIDRs) == 0 {
		mux.Use(middleware.ClientIPFromRemoteAddr)
	} else {
		mux.Use(middleware.ClientIPFromXFF(app.config.HTTP.TrustedProxyCIDRs...))
	}
	if app.config.Environment == config.Development {
		mux.Use(middleware.Logger)
	}

	mux.Use(middleware.Recoverer)
	mux.Use(httprate.LimitBy(1_000, 1*time.Minute, clientIPRateLimitKey))
	mux.Use(middleware.Timeout(15 * time.Second))
	mux.Use(middleware.NoCache)

	mux.Get("/readyz", app.readiness)

	mux.Route("/api", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(app.rwTransaction)
			r.Post("/users", app.usersRegistration)
		})
		r.Group(func(r chi.Router) {
			r.Use(app.readonlyTransaction)
			r.Post("/users/login", app.usersLogin)
			r.Get("/tags", app.tagsGet)
		})

		r.Group(func(r chi.Router) {
			r.Use(app.sessionManager.LoadAndSaveHeader)
			r.Use(app.readonlyTransaction)
			r.Get("/profiles/{username}", app.profilesGet)
			r.Get("/articles", app.articlesList)
			r.Get("/articles/{slug}", app.articleGet)
			r.Get("/articles/{slug}/comments", app.articlesGetComments)
		})
		r.Group(func(r chi.Router) {
			r.Use(app.sessionManager.LoadAndSaveHeader)
			r.Use(app.authenticatedOnly)

			r.Group(func(r chi.Router) {
				r.Use(app.rwTransaction)
				r.Put("/user", app.usersUpdate)
				r.Post("/profiles/{username}/follow", app.profilesFollow)
				r.Delete("/profiles/{username}/follow", app.profilesUnfollow)
				r.Post("/articles", app.articlesCreate)
				r.Put("/articles/{slug}", app.articlesUpdate)
				r.Delete("/articles/{slug}", app.articlesDelete)
				r.Post("/articles/{slug}/comments", app.articlesAddComment)
				r.Delete("/articles/{slug}/comments/{id}", app.articlesDeleteComment)
				r.Post("/articles/{slug}/favorite", app.articlesFavorite)
				r.Delete("/articles/{slug}/favorite", app.articlesUnfavorite)
			})
			r.Group(func(r chi.Router) {
				r.Use(app.readonlyTransaction)
				r.Get("/user", app.usersGetCurrent)
				r.Get("/articles/feed", app.articlesFeed)
			})
		})
	})

	return mux
}

func clientIPRateLimitKey(r *http.Request) (string, error) {
	return httprate.CanonicalizeIP(middleware.GetClientIP(r.Context())), nil
}

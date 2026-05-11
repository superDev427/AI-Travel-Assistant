// Package httpapi wires the chi router, middleware, and the embedded UI.
package httpapi

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/xm/travel-assistant/internal/agent"
	"github.com/xm/travel-assistant/internal/observability"
	"github.com/xm/travel-assistant/internal/storage/repos"
)

//go:embed ui/*
var uiFS embed.FS

// Deps bundles everything the handlers need.
type Deps struct {
	Logger      *slog.Logger
	Agent       *agent.Agent
	ChatRepo    *repos.ChatRepo
	BookingRepo *repos.BookingRepo
	DemoMode    bool
}

// NewRouter builds the chi router with all routes wired.
func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(observability.AccessLog(d.Logger))

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if d.DemoMode {
			_, _ = w.Write([]byte(`{"status":"ok","demo_mode":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","demo_mode":false}`))
	})

	r.Post("/chat", handleChat(d))
	r.Get("/sessions/{id}/messages", handleSessionMessages(d))
	r.Get("/bookings", handleBookings(d))

	// Static UI served from web/ (embedded). The directory is mapped onto
	// "/" so visiting http://localhost:8080/ lands on the chat page.
	sub, err := fs.Sub(uiFS, "ui")
	if err == nil {
		r.Handle("/*", http.FileServer(http.FS(sub)))
	}
	return r
}

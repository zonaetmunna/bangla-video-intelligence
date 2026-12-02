// Package httpapi wires the HTTP routes. See contracts/openapi/api.yaml.
package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/rag"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/search"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// Checker reports whether a dependency (Postgres, Redis) is reachable.
type Checker func(ctx context.Context) error

// Deps are the things the router needs. With a nil Repo only /healthz and /readyz work.
type Deps struct {
	Logger *slog.Logger
	Checks map[string]Checker

	Repo   store.Repo
	Store  storage.Store
	Queue  pipeline.Enqueuer
	Search *search.Service
	Asker  *rag.Asker

	// AdminToken guards admin endpoints. Empty means admin endpoints are turned off.
	AdminToken string
	// AllowedHosts for source_url imports.
	AllowedHosts []string
	// AskLimit (default 10 per IP per hour) and SearchLimit (default 120 per IP per minute).
	AskLimit    *RateLimiter
	SearchLimit *RateLimiter
	// UploadTTL is how long a presigned upload URL works (default 1 h).
	UploadTTL time.Duration
	// EventsPoll is how often /jobs/{id}/events checks the job (default 1 s).
	EventsPoll time.Duration
	// EmbedModel is stored in new jobs (the model the embed step uses).
	EmbedModel string
}

type server struct{ Deps }

// NewRouter returns the root handler.
func NewRouter(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if d.AskLimit == nil {
		d.AskLimit = NewRateLimiter(10, time.Hour)
	}
	if d.SearchLimit == nil {
		d.SearchLimit = NewRateLimiter(120, time.Minute)
	}
	if d.UploadTTL == 0 {
		d.UploadTTL = time.Hour
	}
	if d.EventsPoll == 0 {
		d.EventsPoll = time.Second
	}
	s := &server{d}

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)

	short := func(r chi.Router) { r.Use(middleware.Timeout(60 * time.Second)) }

	r.Group(func(r chi.Router) {
		short(r)
		r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
		r.Get("/readyz", readyHandler(d.Checks))
	})

	r.Route("/api/v1", func(api chi.Router) {
		api.NotFound(func(w http.ResponseWriter, r *http.Request) {
			WriteProblem(w, http.StatusNotFound, "not_found", "Not found", r.URL.Path)
		})
		api.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			WriteProblem(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", r.URL.Path)
		})
		if d.Repo == nil {
			return
		}
		api.Group(func(api chi.Router) {
			short(api)
			api.With(s.requireAdmin).Post("/videos", s.createVideo)
			api.Get("/videos", s.listVideos)
			api.Get("/videos/{id}", s.getVideo)
			api.With(s.requireAdmin).Post("/videos/{id}/process", s.processVideo)
			api.Get("/videos/{id}/transcript", s.getTranscript)
			api.Get("/videos/{id}/subtitles.vtt", s.getSubtitles)
			api.Get("/videos/{id}/chapters", s.getChapters)
			api.Get("/videos/{id}/quiz", s.getQuiz)
			api.Get("/search", s.search)
			api.With(s.requireAdmin).Get("/jobs/{id}", s.getJob)
			api.With(s.requireAdmin).Post("/jobs/{id}/cancel", s.cancelJob)
		})
		// Streaming routes have no 60 s timeout.
		api.Post("/videos/{id}/ask", s.ask)
		api.With(s.requireAdmin).Get("/jobs/{id}/events", s.jobEvents)
	})
	return r
}

func readyHandler(checks map[string]Checker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status, code := "ok", http.StatusOK
		results := make(map[string]string, len(checks))
		for name, check := range checks {
			if check == nil {
				continue
			}
			if err := check(ctx); err != nil {
				results[name] = err.Error()
				status, code = "degraded", http.StatusServiceUnavailable
				continue
			}
			results[name] = "ok"
		}
		writeJSON(w, code, map[string]any{"status": status, "checks": results})
	}
}

// Problem is an RFC 9457 error body.
type Problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
	Code     string `json:"code,omitempty"`
}

// WriteProblem writes an application/problem+json response.
func WriteProblem(w http.ResponseWriter, status int, code, title, instance string) {
	writeProblem(w, Problem{Type: "about:blank", Title: title, Status: status, Code: code, Instance: instance})
}

func writeProblem(w http.ResponseWriter, p Problem) {
	if p.Type == "" {
		p.Type = "about:blank"
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// problem writes a Problem with a detail message.
func problem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	writeProblem(w, Problem{Title: http.StatusText(status), Status: status, Code: code, Detail: detail, Instance: r.URL.Path})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

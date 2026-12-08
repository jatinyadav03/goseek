// Package server exposes the engine over HTTP (JSON API + web UI).
package server

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"goseek/internal/engine"
)

// New returns the HTTP handler. ui holds the static web files.
//
//	GET /api/search?q=...&page=1&size=10
//	GET /api/suggest?q=...&k=8
//	GET /api/stats
//	GET /healthz
//	GET /            (web UI)
func New(e *engine.Engine, ui fs.FS, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		if q == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing query parameter q"})
			return
		}
		writeJSON(w, http.StatusOK, e.Search(q, intParam(r, "page", 1), intParam(r, "size", 10)))
	})

	mux.HandleFunc("GET /api/suggest", func(w http.ResponseWriter, r *http.Request) {
		s := e.Suggest(r.URL.Query().Get("q"), intParam(r, "k", 8))
		if s == nil {
			s = []string{}
		}
		writeJSON(w, http.StatusOK, s)
	})

	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, e.Stats())
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})

	mux.Handle("GET /", http.FileServerFS(ui))

	return logRequests(log, mux)
}

func intParam(r *http.Request, name string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil {
		return v
	}
	return def
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// logRequests is middleware: it wraps every handler to log method, path,
// status and latency.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Info("request", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "took", time.Since(start).Round(time.Microsecond))
	})
}

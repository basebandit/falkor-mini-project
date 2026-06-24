package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/basebandit/falkor-mini-project/internal/config"
	"github.com/basebandit/falkor-mini-project/internal/graph"
	"github.com/basebandit/falkor-mini-project/internal/llm"
	"github.com/basebandit/falkor-mini-project/internal/memory"
)

// Server holds the dependencies shared across HTTP handlers.
type Server struct {
	cfg    *config.Config
	llm    *llm.Client
	mem    *memory.Store
	graph  *graph.Store
	logger *slog.Logger
}

// New returns a Server wired with the given dependencies.
func New(cfg *config.Config, llmClient *llm.Client, mem *memory.Store, graphStore *graph.Store, logger *slog.Logger) *Server {
	return &Server{
		cfg:    cfg,
		llm:    llmClient,
		mem:    mem,
		graph:  graphStore,
		logger: logger,
	}
}

// Routes returns the HTTP handler with all routes registered.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.healthz)
	mux.HandleFunc("/memory/add", s.addMemory)
	mux.HandleFunc("/memory/search", s.searchMemory)
	mux.HandleFunc("/graph/add", s.addGraphFact)
	mux.HandleFunc("/agent/ask", s.agentAsk)
	return s.logRequests(mux)
}

// statusRecorder captures the response status code for logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logRequests logs every request: method, path, status, duration.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration", time.Since(start),
		)
	})
}

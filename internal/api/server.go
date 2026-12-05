// docs/implementation-rules/internal-core.md#package-boundary
package api

import (
	"context"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/agentfeedback/agentfeedback/v4/internal/core"
	"github.com/agentfeedback/agentfeedback/v4/internal/mcp"
	"github.com/agentfeedback/agentfeedback/v4/internal/store"
)

var Features = []string{"q", "stats", "export.after_id", "export.limit", "import", "mcp", "redaction"}

type Config struct {
	Service         *core.Service
	DB              *store.DB
	APIKey          string
	ShuttingDown    *atomic.Bool
	Registry        *prometheus.Registry
	PublicURL       string
	MCPInstructions string
	NoMCP           bool
	NoMetrics       bool
	NoHealth        bool
}

type Server struct {
	svc          *core.Service
	db           *store.DB
	apiKey       string
	shuttingDown *atomic.Bool
	registry     *prometheus.Registry
	metrics      *metrics
	publicURL    string
	mcp          *mcp.Handler
	noMCP        bool
	noMetrics    bool
	noHealth     bool
}

func New(cfg Config) *Server {
	shuttingDown := cfg.ShuttingDown
	if shuttingDown == nil {
		shuttingDown = &atomic.Bool{}
	}
	s := &Server{
		svc:          cfg.Service,
		db:           cfg.DB,
		apiKey:       cfg.APIKey,
		shuttingDown: shuttingDown,
		publicURL:    cfg.PublicURL,
		noMCP:        cfg.NoMCP,
		noMetrics:    cfg.NoMetrics,
		noHealth:     cfg.NoHealth,
	}
	if !cfg.NoMetrics {
		s.registry = cfg.Registry
		if s.registry == nil {
			s.registry = prometheus.NewRegistry()
		}
		s.metrics = newMetrics(s.registry, cfg.Service, cfg.DB)
	}
	if cfg.NoMCP {
		return s
	}
	s.mcp = mcp.New(mcp.Config{Service: cfg.Service, Instructions: cfg.MCPInstructions, ErrorBody: ToolErrorBody,
		ObserveCreate: s.observeCreate, BuildFailed: writeErr})
	return s
}

func (s *Server) Handler() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /api/v1/openapi.json", s.handleOpenAPI)
	public.HandleFunc("GET /api/v1/schemas", s.handleSchemas)
	public.HandleFunc("GET /api/v1/schemas/{kind}/{version}", s.handleSchema)

	api := http.NewServeMux()
	api.HandleFunc("POST /api/v1/submissions", s.handleCreate)
	api.HandleFunc("GET /api/v1/submissions", s.handleList)
	api.HandleFunc("GET /api/v1/submissions/{id}", s.handleGet)
	api.HandleFunc("PATCH /api/v1/submissions/{id}", s.handleMark)
	api.HandleFunc("DELETE /api/v1/submissions/{id}", s.handleRedact)
	api.HandleFunc("POST /api/v1/submissions/processed", s.handleMarkBatch)
	api.HandleFunc("GET /api/v1/stats", s.handleStats)
	api.HandleFunc("GET /api/v1/export", s.handleExport)
	api.HandleFunc("HEAD /api/v1/export", s.handleExportHead)
	api.HandleFunc("POST /api/v1/import", s.handleImport)
	api.HandleFunc("GET /api/v1/meta", s.handleMeta)

	mux := http.NewServeMux()
	// docs/security.md#access-and-network
	if !s.noHealth {
		mux.HandleFunc("GET /health", s.handleHealth)
		mux.HandleFunc("GET /ready", s.handleReady)
	}
	if !s.noMetrics {
		mux.Handle("GET /metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{}))
	}
	mux.Handle("/api/v1/", s.apiV1(public, onlyPostProcessed(jsonRouteErrors(api, nil))))
	mux.HandleFunc("GET /skill", s.handleSkill)
	mux.HandleFunc("GET /.well-known/agentfeedback.json", s.handleDiscovery)
	if !s.noMCP {
		mux.Handle("/mcp", s.handleMCP(false))
		mux.Handle("/mcp/{project}", s.handleMCP(true))
		mux.Handle("/mcp/", keyedNotFound(s.apiKey))
	}

	// docs/implementation-rules/internal-api.md#routing-and-route-errors
	notCanonical := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := cleanPath(r.URL.EscapedPath()); s.underKey(p) {
			keyedNotFound(s.apiKey).ServeHTTP(w, r)
			return
		}
		notFound(w, r)
	})

	// docs/implementation-rules/internal-api.md#middleware-logging-and-metrics
	return requestID(s.observe(recoverPanic(jsonRouteErrors(mux, notCanonical))))
}

// docs/implementation-rules/internal-api.md#routing-and-route-errors
func onlyPostProcessed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/submissions/processed" && r.Method != http.MethodPost {
			methodNotAllowed(w, r, http.MethodPost)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// docs/implementation-rules/internal-api.md#routing-and-route-errors
func (s *Server) apiV1(public *http.ServeMux, private http.Handler) http.Handler {
	auth := requireAPIKey(s.apiKey)(private)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h, pattern := public.Handler(r)
		switch {
		case pattern != "" && !redirected(r, pattern):
			public.ServeHTTP(w, r)
			return
		case pattern == "":
			probe := &discardWriter{}
			h.ServeHTTP(probe, r)
			if probe.status == http.StatusMethodNotAllowed {
				methodNotAllowed(w, r, probe.Header().Get("Allow"))
				return
			}
		}
		auth.ServeHTTP(w, r)
	})
}

func cleanPath(p string) string {
	if p == "" {
		return "/"
	}
	if p[0] != '/' {
		p = "/" + p
	}
	np := path.Clean(p)
	if p[len(p)-1] == '/' && np != "/" {
		np += "/"
	}
	return np
}

func redirected(r *http.Request, pattern string) bool {
	p := r.URL.EscapedPath()
	if p != cleanPath(p) {
		return true
	}
	if pattern == "" {
		return false
	}
	pat := pattern
	if _, after, found := strings.Cut(pattern, " "); found {
		pat = after
	}
	return strings.HasSuffix(pat, "/") && !strings.HasPrefix(p, pat)
}

// docs/implementation-rules/internal-api.md#routing-and-route-errors
func (s *Server) underKey(p string) bool {
	roots := []string{"/api/v1", "/mcp"}
	if s.noMCP {
		roots = roots[:1]
	}
	for _, root := range roots {
		if p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

// docs/implementation-rules/internal-api.md#routing-and-route-errors
func keyedNotFound(apiKey string) http.Handler {
	nf := requireAPIKey(apiKey)(http.HandlerFunc(notFound))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		nf.ServeHTTP(w, r)
	})
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusNotFound, core.CodeNotFound, "no such route", nil)
}

type discardWriter struct {
	header http.Header
	status int
}

func (d *discardWriter) Header() http.Header {
	if d.header == nil {
		d.header = http.Header{}
	}
	return d.header
}

func (d *discardWriter) Write(b []byte) (int, error) {
	if d.status == 0 {
		d.status = http.StatusOK
	}
	return len(b), nil
}

func (d *discardWriter) WriteHeader(code int) {
	if d.status == 0 {
		d.status = code
	}
}

// docs/implementation-rules/internal-api.md#routing-and-route-errors
func jsonRouteErrors(mux *http.ServeMux, onRedirect http.Handler) http.Handler {
	if onRedirect == nil {
		onRedirect = http.HandlerFunc(notFound)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if redirected(r, pattern) {
			onRedirect.ServeHTTP(w, r)
			return
		}
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		probe := &discardWriter{}
		h.ServeHTTP(probe, r)
		switch {
		case probe.status == http.StatusMethodNotAllowed:
			methodNotAllowed(w, r, probe.Header().Get("Allow"))
		case probe.status >= 300 && probe.status < 400:
			onRedirect.ServeHTTP(w, r)
		default:
			notFound(w, r)
		}
	})
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request, allow string) {
	if allow != "" {
		w.Header().Set("Allow", allow)
	}
	msg := "method not allowed for this route"
	if allow != "" {
		msg += "; allowed: " + allow
	}
	writeError(w, r, http.StatusMethodNotAllowed, codeMethodNotAllowed, msg, nil)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

// docs/implementation-rules/internal-api.md#operational-endpoints
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.shuttingDown.Load() {
		writeError(w, r, http.StatusServiceUnavailable, core.CodeUnavailable, "the service is shutting down", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if !s.dbReady(ctx) {
		writeError(w, r, http.StatusServiceUnavailable, core.CodeUnavailable, "the database is unavailable or its schema is not the expected version", nil)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("READY"))
}

func (s *Server) dbReady(ctx context.Context) bool {
	if s.db == nil || s.db.Ping(ctx) != nil {
		return false
	}
	current, err := s.db.SchemaVersion(ctx)
	if err != nil {
		return false
	}
	known, err := store.KnownSchemaVersion()
	return err == nil && current == known
}

// Package api implements the versioned HTTP API for codesage (prefix /v1).
//
// Design goals: read-mostly, JSON everywhere, unauthenticated by default
// (bind to localhost), streamable progress via Server-Sent Events, and a
// stable contract so IDE plugins and agents can rely on it.
package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/codesage/codesage/internal/index"
	"github.com/codesage/codesage/internal/query"
	"github.com/codesage/codesage/internal/version"
)

// Server handles all /v1 routes.
type Server struct {
	eng     *index.Engine
	logger  *slog.Logger
	started time.Time
}

// New builds an API server bound to an engine. A nil logger defaults to the
// process logger (logging is best-effort; handlers never rely on it).
func New(eng *index.Engine, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{eng: eng, logger: logger, started: time.Now()}
}

// Handler assembles the routed, middleware-wrapped handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("GET /v1/version", s.handleVersion)
	mux.HandleFunc("GET /v1/stats", s.handleStats)
	mux.HandleFunc("GET /v1/jobs", s.handleJobs)
	mux.HandleFunc("GET /v1/query", s.handleQuery)
	mux.HandleFunc("GET /v1/suggest", s.handleSuggest)
	mux.HandleFunc("GET /v1/symbol/{name}", s.handleSymbol)
	mux.HandleFunc("GET /v1/graph/{id}/callers", s.handleCallers)
	mux.HandleFunc("GET /v1/graph/{id}/callees", s.handleCallees)
	mux.HandleFunc("GET /v1/importers", s.handleImporters)
	mux.HandleFunc("GET /v1/files", s.handleFiles)
	mux.HandleFunc("POST /v1/index", s.handleIndex)
	mux.HandleFunc("GET /v1/events", s.handleEvents)
	mux.HandleFunc("GET /v1/file/{path...}", s.handleFile)
	// The UI ships an inline data-URL favicon, so /favicon.ico only occurs
	// for bookmarks/legacy clients; answer 204 instead of a noisy 404.
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	// exact-root catch-all so unmatched paths fall through to 404/405;
	// GET / serves the embedded Web UI (JSON when the client asks for it)
	mux.HandleFunc("GET /{$}", s.handleRoot)

	return s.middleware(mux)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rid := requestID(r)
		wrap := &statusWriter{ResponseWriter: w, status: 200}
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("panic in handler", "panic", rec, "path", r.URL.Path)
				writeJSON(wrap, http.StatusInternalServerError, map[string]string{
					"error":   "internal server error",
					"request": rid,
				})
			}
			s.logger.Info("http",
				"rid", rid,
				"method", r.Method,
				"path", r.URL.Path,
				"status", wrap.status,
				"dur", time.Since(start).Round(time.Microsecond).String(),
			)
		}()
		next.ServeHTTP(wrap, r)
	})
}

func requestID(r *http.Request) string {
	if id := r.Header.Get("X-Request-Id"); id != "" {
		return id
	}
	return fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000)
}

// statusWriter captures the response status code and passes through
// streaming support (http.Flusher) so SSE/streaming handlers keep working
// through the middleware.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Flush implements http.Flusher by delegating to the underlying writer.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// -- helpers ----------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) hErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// -- handlers ---------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"uptime":  time.Since(s.started).Round(time.Second).String(),
		"symbols": s.eng.Graph.Len(),
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": version.VersionNumber(),
		"commit":  version.Commit,
		"goos":    runtime.GOOS,
		"goarch":  runtime.GOARCH,
		"string":  version.String(),
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st := s.eng.LastStats()
	// Refresh from graph so stats are always live.
	gs := s.eng.Graph.Stats()
	st.Stats = gs
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.eng.Jobs()})
}

func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		s.hErr(w, http.StatusBadRequest, "missing ?q= parameter")
		return
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 25)
	res := query.Run(s.eng.Graph, query.Query{Text: q, Limit: limit, Lang: r.URL.Query().Get("lang")})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSuggest(w http.ResponseWriter, r *http.Request) {
	prefix := strings.TrimSpace(r.URL.Query().Get("q"))
	if prefix == "" {
		s.hErr(w, http.StatusBadRequest, "missing ?q= parameter")
		return
	}
	sugg := query.Suggestions(s.eng.Graph, prefix, atoiDefault(r.URL.Query().Get("limit"), 15))
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": sugg})
}

func (s *Server) handleSymbol(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	syms := s.eng.Symbol(name)
	if len(syms) == 0 {
		s.hErr(w, http.StatusNotFound, "no symbol named "+name)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "symbols": syms})
}

func (s *Server) handleCallers(w http.ResponseWriter, r *http.Request) {
	depth := atoiDefault(r.URL.Query().Get("depth"), 1)
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    r.PathValue("id"),
		"callers": s.eng.Callers(s.resolveGraphID(r), depth),
		"depth":   depth,
	})
}

func (s *Server) handleCallees(w http.ResponseWriter, r *http.Request) {
	depth := atoiDefault(r.URL.Query().Get("depth"), 1)
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    r.PathValue("id"),
		"callees": s.eng.Callees(s.resolveGraphID(r), depth),
		"depth":   depth,
	})
}

// resolveGraphID maps the path name to a graph node id: a literal node id
// is used verbatim, otherwise the best search hit is used (mirroring the
// CLI's `codesage graph` behavior).
func (s *Server) resolveGraphID(r *http.Request) string {
	name := r.PathValue("id")
	if s.eng.Graph.Has(name) {
		return name
	}
	if syms := s.eng.Symbol(name); len(syms) > 0 {
		return syms[0].ID
	}
	if hits := s.eng.Search(name, 1, ""); len(hits) > 0 {
		return hits[0].ID
	}
	return ""
}

func (s *Server) handleImporters(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		s.hErr(w, http.StatusBadRequest, "missing ?name= parameter")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "files": s.eng.Graph.Importers(name)})
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	langFilter := r.URL.Query().Get("lang")
	files := s.eng.Files()
	if langFilter != "" {
		filtered := files[:0]
		for _, f := range files {
			if string(f.Lang) == langFilter {
				filtered = append(filtered, f)
			}
		}
		files = filtered
	}
	// pagination
	page := atoiDefault(r.URL.Query().Get("page"), 1)
	per := atoiDefault(r.URL.Query().Get("per"), 200)
	if page < 1 {
		page = 1
	}
	if per < 1 || per > 1000 {
		per = 200
	}
	start := (page - 1) * per
	if start > len(files) {
		start = len(files)
	}
	end := start + per
	if end > len(files) {
		end = len(files)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": len(files),
		"page":  page,
		"per":   per,
		"files": files[start:end],
	})
}

// indexRequest is the POST /v1/index body.
type indexRequest struct {
	Root    string   `json:"root"`
	Workers int      `json:"workers"`
	Exclude []string `json:"exclude"`
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	var req indexRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.hErr(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.Root == "" {
		req.Root = s.eng.Config().Root
	}
	// exclude reuses the engine matcher; runtime overrides would require a
	// rebuild — document that /v1/index honors the configured excludes.
	go func() {
		ctx := r.Context()
		if _, err := s.eng.Index(ctx, req.Root, false); err != nil {
			s.logger.Error("index job failed", "root", req.Root, "err", err)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":  "accepted",
		"root":    req.Root,
		"workers": req.Workers,
		"hint":    "poll GET /v1/jobs to track progress",
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		s.hErr(w, http.StatusNotImplemented, "streaming not supported")
		return
	}
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	// Initial snapshot event so clients connect to fresh state.
	fmt.Fprintf(w, "event: hello\ndata: {\"symbols\":%d}\n\n", s.eng.Graph.Len())
	_ = rc.Flush()

	events := s.eng.Events()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-events:
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			_ = rc.Flush()
		}
	}
}

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 {
		return def
	}
	return n
}

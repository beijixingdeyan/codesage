package api

import (
	_ "embed"
	"net/http"
	"strings"

	"github.com/codesage/codesage/internal/symtab"
	"github.com/codesage/codesage/internal/version"
)

// uiHTML is the single-page web UI embedded into the binary so that
// `codesage serve` exposes a fully self-contained visual interface at the
// root URL — no external assets, no CDN, no build step. Keeping the whole
// frontend in one file preserves the zero-dependency, single-binary story.
//
//go:embed ui.html
var uiHTML []byte

// handleRoot serves the embedded web UI. Clients that explicitly ask for
// JSON (Accept: application/json, e.g. curl) still get the machine-readable
// service descriptor for backward compatibility.
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": "codesage",
			"version": version.VersionNumber(),
			"api":     "/v1",
			"ui":      "open GET / in a browser for the embedded web UI",
			"endpoints": []string{
				"/v1/health", "/v1/version", "/v1/stats", "/v1/query", "/v1/suggest",
				"/v1/symbol/{name}", "/v1/graph/{id}/callers", "/v1/graph/{id}/callees",
				"/v1/importers", "/v1/files", "/v1/file/{path...}", "/v1/jobs",
				"/v1/index", "/v1/events",
			},
		})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(uiHTML)
}

// handleFile returns every symbol of one indexed file. The path may contain
// slashes and is matched verbatim against the symbol File field.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.PathValue("path"), "/")
	if path == "" {
		s.hErr(w, http.StatusBadRequest, "missing file path (GET /v1/file/{path})")
		return
	}
	var syms []*symtab.Symbol
	for _, sym := range s.eng.Graph.AllSymbols() {
		if sym.File == path {
			syms = append(syms, sym)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    path,
		"count":   len(syms),
		"symbols": syms,
	})
}

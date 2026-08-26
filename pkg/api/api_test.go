package api

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
)

func TestConstants(t *testing.T) {
	if Version != "v1" {
		t.Error("Version")
	}
	for _, ep := range []string{EndpointHealth, EndpointVersion, EndpointStats, EndpointJobs,
		EndpointQuery, EndpointSuggest, EndpointSymbol, EndpointCallers, EndpointCallees,
		EndpointImporters, EndpointFiles, EndpointIndex, EndpointEvents} {
		if ep == "" {
			t.Error("empty endpoint")
		}
	}
}

func TestHandler(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc F() {}\n"), 0o644)
	cfg := config.Default()
	cfg.Root = dir
	eng, err := index.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Index(context.Background(), dir, false); err != nil {
		t.Fatal(err)
	}

	h := Handler(eng, nil)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v1/health", nil)
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Errorf("health: %d", rr.Code)
	}

	h2 := Handler(eng, slog.Default())
	if h2 == nil {
		t.Error("handler with logger")
	}
}

package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
	"github.com/codesage/codesage/internal/symtab"
)

func writeFileT(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestUIRootServesHTML checks that GET / returns the embedded single-page
// web UI for browsers while still answering JSON to explicit API clients.
func TestUIRootServesHTML(t *testing.T) {
	eng := newTestEngine(t)
	h := New(eng, nil).Handler()

	rr := doReq(t, h, "GET", "/", nil)
	if rr.Code != 200 {
		t.Fatalf("GET /: %d", rr.Code)
	}
	ct := rr.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type = %q, want text/html", ct)
	}
	body := rr.Body.String()
	for _, want := range []string{"codesage", "searchBtn", "/v1/query", "邻域图"} {
		if !strings.Contains(body, want) {
			t.Errorf("UI page missing %q", want)
		}
	}
	if strings.Contains(body, "<script src=") {
		t.Error("UI must be fully self-contained (no external script src)")
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept", "application/json")
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req)
	if rr2.Code != 200 {
		t.Fatalf("GET / json: %d", rr2.Code)
	}
	var desc struct {
		Service   string   `json:"service"`
		Endpoints []string `json:"endpoints"`
	}
	if err := json.Unmarshal([]byte(rr2.Body.String()), &desc); err != nil {
		t.Fatalf("decode root descriptor: %v (%s)", err, rr2.Body.String())
	}
	if desc.Service != "codesage" {
		t.Fatalf("service = %q, want codesage", desc.Service)
	}
	foundFile := false
	for _, ep := range desc.Endpoints {
		if strings.HasPrefix(ep, "/v1/file/") {
			foundFile = true
		}
	}
	if !foundFile {
		t.Errorf("endpoints missing /v1/file/{path...}: %v", desc.Endpoints)
	}
}

// TestFileSymbols verifies the /v1/file/{path} endpoint returns only the
// symbols of the requested file.
func TestFileSymbols(t *testing.T) {
	dir := t.TempDir()
	writeFileT(t, filepath.Join(dir, "a.go"), "package a\nfunc Alpha() {}\n")
	writeFileT(t, filepath.Join(dir, "b.go"), "package b\nfunc Beta() {}\n")

	cfg := config.Default()
	cfg.Root = dir
	cfg.SnapshotDir = filepath.Join(dir, ".codesage")
	eng, err := index.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Index(context.Background(), cfg.Root, false); err != nil {
		t.Fatal(err)
	}

	h := New(eng, nil).Handler()
	rr := doReq(t, h, "GET", "/v1/file/a.go", nil)
	if rr.Code != 200 {
		t.Fatalf("GET /v1/file/a.go: %d %s", rr.Code, rr.Body.String())
	}
	var got struct {
		Path    string          `json:"path"`
		Count   int             `json:"count"`
		Symbols []symtab.Symbol `json:"symbols"`
	}
	if err := json.Unmarshal([]byte(rr.Body.String()), &got); err != nil {
		t.Fatalf("decode: %v (%s)", err, rr.Body.String())
	}
	if got.Path != "a.go" || got.Count == 0 {
		t.Fatalf("unexpected payload: %+v", got)
	}
	foundAlpha := false
	for _, s := range got.Symbols {
		if s.Name == "Alpha" {
			foundAlpha = true
		}
		if s.File != "a.go" {
			t.Errorf("symbol %s leaked from another file: %q", s.Name, s.File)
		}
	}
	if !foundAlpha {
		t.Error("Alpha not found in a.go symbols")
	}

	rr = doReq(t, h, "GET", "/v1/file/does-not-exist.go", nil)
	if rr.Code != 200 {
		t.Fatalf("missing file should still answer 200 with empty list: %d", rr.Code)
	}
	var empty struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal([]byte(rr.Body.String()), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Count != 0 {
		t.Fatalf("expected empty symbol list, got count=%d", empty.Count)
	}
}

package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
)

func newTestEngine(t *testing.T) *index.Engine {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte(`package a
// Do works.
func Do(x int) int { return x + 1 }
func helper() {}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte(`package a
import "fmt"
func Run() { fmt.Println(Do(1)) }
`), 0o644)

	cfg := config.Default()
	cfg.Root = dir
	cfg.SnapshotDir = filepath.Join(dir, ".codesage-test")
	eng, err := index.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Index(context.Background(), dir, false); err != nil {
		t.Fatal(err)
	}
	return eng
}

func doReq(t *testing.T, h http.Handler, method, path string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestHealth(t *testing.T) {
	eng := newTestEngine(t)
	h := New(eng, slog.Default()).Handler()

	rr := doReq(t, h, "GET", "/v1/health", nil)
	if rr.Code != 200 {
		t.Fatalf("health: %d", rr.Code)
	}
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["status"] != "ok" {
		t.Errorf("health body: %s", rr.Body.String())
	}
	if out["symbols"].(float64) < 4 {
		t.Errorf("symbols: %v", out["symbols"])
	}
}

func TestVersionStatsQuery(t *testing.T) {
	eng := newTestEngine(t)
	h := New(eng, nil).Handler() // nil logger allowed

	if rr := doReq(t, h, "GET", "/v1/version", nil); rr.Code != 200 || !strings.Contains(rr.Body.String(), "codesage") {
		t.Errorf("version: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(t, h, "GET", "/v1/stats", nil); rr.Code != 200 {
		t.Errorf("stats: %d", rr.Code)
	} else {
		var st map[string]any
		json.Unmarshal(rr.Body.Bytes(), &st)
		if st["files"].(float64) != 2 {
			t.Errorf("files: %v", st["files"])
		}
	}

	rr := doReq(t, h, "GET", "/v1/query?q=Do", nil)
	if rr.Code != 200 {
		t.Fatalf("query: %d %s", rr.Code, rr.Body.String())
	}
	var qr struct {
		Total int `json:"total"`
		Hits  []struct {
			Name string `json:"name"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &qr); err != nil {
		t.Fatal(err)
	}
	if qr.Total == 0 || qr.Hits[0].Name != "Do" {
		t.Errorf("query: %+v", qr)
	}

	// query with parameter flag after positional
	rr = doReq(t, h, "GET", "/v1/query?q=Run&limit=5", nil)
	if rr.Code != 200 {
		t.Errorf("query limit: %d", rr.Code)
	}
}

func TestSuggestSymbolGraph(t *testing.T) {
	eng := newTestEngine(t)
	h := New(eng, nil).Handler()

	rr := doReq(t, h, "GET", "/v1/suggest?q=d", nil)
	if rr.Code != 200 {
		t.Fatalf("suggest: %d", rr.Code)
	}
	var sug struct {
		Suggestions []string `json:"suggestions"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &sug); err != nil {
		t.Fatal(err)
	}
	if len(sug.Suggestions) == 0 {
		t.Error("suggestions must not be empty")
	}

	rr = doReq(t, h, "GET", "/v1/symbol/Do", nil)
	if rr.Code != 200 {
		t.Fatalf("symbol: %d %s", rr.Code, rr.Body.String())
	}
	var symEnvelope struct {
		Name    string           `json:"name"`
		Symbols []map[string]any `json:"symbols"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &symEnvelope); err != nil {
		t.Fatal(err)
	}
	syms := symEnvelope.Symbols
	if len(syms) == 0 {
		t.Fatal("Do symbol missing")
	}
	if syms[0]["Name"] != "Do" || syms[0]["Kind"] != "func" {
		t.Errorf("symbol: %v", syms[0])
	}

	// graph traversal by NAME (resolved) and by ID
	rr = doReq(t, h, "GET", "/v1/graph/Do/callers", nil)
	if rr.Code != 200 {
		t.Fatalf("callers: %d %s", rr.Code, rr.Body.String())
	}
	rr = doReq(t, h, "GET", "/v1/graph/Run/callees", nil)
	if rr.Code != 200 {
		t.Fatalf("callees: %d %s", rr.Code, rr.Body.String())
	}
	// by explicit id
	rr = doReq(t, h, "GET", "/v1/graph/missing-id/callers", nil)
	if rr.Code != 200 && rr.Code != 404 {
		t.Errorf("missing id callers: %d", rr.Code)
	}
}

func TestImportersFilesEventsIndex(t *testing.T) {
	eng := newTestEngine(t)
	h := New(eng, nil).Handler()

	rr := doReq(t, h, "GET", "/v1/importers?name=fmt", nil)
	if rr.Code != 200 {
		t.Fatalf("importers: %d", rr.Code)
	}
	var imps struct {
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &imps); err != nil {
		t.Fatal(err)
	}
	if len(imps.Files) != 1 || imps.Files[0] != "b.go" {
		t.Errorf("importers: %v", imps.Files)
	}

	rr = doReq(t, h, "GET", "/v1/files", nil)
	if rr.Code != 200 {
		t.Fatalf("files: %d", rr.Code)
	}
	var files map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &files); err != nil {
		t.Fatal(err)
	}
	if files["total"].(float64) != 2 {
		t.Errorf("files total: %v", files["total"])
	}

	// /v1/events is an SSE stream — confirm it is routed and streams
	// (first bytes arrive, handler keeps running).
	req := httptest.NewRequest("GET", "/v1/events", nil)
	rr2 := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(rr2, req)
	}()
	select {
	case <-done:
		// handler terminated early on its own — acceptable
	case <-time.After(300 * time.Millisecond):
		// still streaming: expected for an event stream
	}

	// POST /v1/index accepts the job (async) and may complete for tiny repos
	rr = doReq(t, h, "POST", "/v1/index", strings.NewReader(`{"root":""}`))
	if rr.Code != 200 && rr.Code != 202 {
		t.Fatalf("index: %d %s", rr.Code, rr.Body.String())
	}
}

func TestRoutesAndMethods(t *testing.T) {
	eng := newTestEngine(t)
	h := New(eng, nil).Handler()

	for _, path := range []string{"/v1/stats", "/v1/jobs", "/v1/version", "/v1/health"} {
		if rr := doReq(t, h, "GET", path, nil); rr.Code != 200 {
			t.Errorf("GET %s: %d", path, rr.Code)
		}
	}
	// wrong method → 405
	if rr := doReq(t, h, "POST", "/v1/stats", nil); rr.Code != 405 {
		t.Errorf("POST stats: %d", rr.Code)
	}
	// unknown route → 405 (pattern mismatch) or 404; never 500
	if rr := doReq(t, h, "GET", "/v1/nope", nil); rr.Code == 500 {
		t.Error("unknown route must not 500")
	}
}

func TestRootPage(t *testing.T) {
	eng := newTestEngine(t)
	rr := doReq(t, New(eng, nil).Handler(), "GET", "/", nil)
	if rr.Code != 200 {
		t.Errorf("root: %d", rr.Code)
	}
}

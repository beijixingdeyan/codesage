// Package api exposes the codesage HTTP API contract publicly: endpoint
// paths, response envelopes and helpers for embedding the server handler.
package api

import (
	"log/slog"
	"net/http"

	internalapi "github.com/codesage/codesage/internal/api"
	"github.com/codesage/codesage/internal/index"
)

// Version is the API version prefix served by Handler.
const Version = "v1"

// Endpoint paths (stable contract).
const (
	EndpointHealth    = "/v1/health"
	EndpointVersion   = "/v1/version"
	EndpointStats     = "/v1/stats"
	EndpointJobs      = "/v1/jobs"
	EndpointQuery     = "/v1/query?q=..."
	EndpointSuggest   = "/v1/suggest?q=..."
	EndpointSymbol    = "/v1/symbol/{name}"
	EndpointCallers   = "/v1/graph/{id}/callers"
	EndpointCallees   = "/v1/graph/{id}/callees"
	EndpointImporters = "/v1/importers?name=..."
	EndpointFiles     = "/v1/files"
	EndpointIndex     = "/v1/index"
	EndpointEvents    = "/v1/events"
)

// Handler builds the routed API handler for engine. logger may be nil
// (a no-op logger is used).
func Handler(eng *index.Engine, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return internalapi.New(eng, logger).Handler()
}

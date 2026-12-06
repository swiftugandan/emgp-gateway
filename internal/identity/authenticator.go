package identity

import (
	"context"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

// Authenticator reads HTTP headers only. It must not POST to the upstream MCP
// server.
type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request, route *config.Route) (*Principal, error)
}

// MetadataHandler serves RFC 9728 documents for every configured route.
type MetadataHandler interface {
	http.Handler
	PathFor(route *config.Route) string
}

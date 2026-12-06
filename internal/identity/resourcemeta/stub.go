package resourcemeta

import (
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type nopHandler struct{}

func (nopHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}

func (nopHandler) PathFor(route *config.Route) string {
	if route == nil {
		return "/.well-known/oauth-protected-resource"
	}
	return "/.well-known/oauth-protected-resource" + route.Path
}

// NewHandler is implemented by workstream B. F0 returns 404 for every path.
func NewHandler(routes []config.Route, auth config.Auth) identity.MetadataHandler {
	_ = routes
	_ = auth
	return nopHandler{}
}

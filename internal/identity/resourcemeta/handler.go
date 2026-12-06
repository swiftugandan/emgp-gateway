package resourcemeta

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type handler struct {
	docs map[string][]byte
}

type document struct {
	Resource               string   `json:"resource"`
	AuthorizationServers   []string `json:"authorization_servers"`
	ScopesSupported        []string `json:"scopes_supported,omitempty"`
	BearerMethodsSupported []string `json:"bearer_methods_supported"`
}

// NewHandler serves RFC 9728 metadata for every configured route.
func NewHandler(routes []config.Route, auth config.Auth) identity.MetadataHandler {
	issuers := make([]string, 0, len(auth.AuthorizationServers))
	for _, s := range auth.AuthorizationServers {
		if s.Issuer != "" {
			issuers = append(issuers, s.Issuer)
		}
	}
	docs := make(map[string][]byte, len(routes))
	for i := range routes {
		rt := routes[i]
		path := PathFor(&rt)
		doc := document{
			Resource:               rt.Resource,
			AuthorizationServers:   issuers,
			ScopesSupported:        rt.ScopesSupported,
			BearerMethodsSupported: []string{"header"},
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(doc); err != nil {
			continue
		}
		docs[path] = buf.Bytes()
	}
	return handler{docs: docs}
}

// PathFor is "/.well-known/oauth-protected-resource" + route.Path.
func PathFor(route *config.Route) string {
	if route == nil {
		return "/.well-known/oauth-protected-resource"
	}
	return "/.well-known/oauth-protected-resource" + route.Path
}

func (h handler) PathFor(route *config.Route) string {
	return PathFor(route)
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, ok := h.docs[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

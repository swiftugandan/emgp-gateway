package resourcemeta_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity/resourcemeta"
)

func TestRFC9728Document(t *testing.T) {
	h := resourcemeta.NewHandler([]config.Route{{
		Path:            "/mcp",
		Resource:        "http://127.0.0.1:8080/mcp",
		ScopesSupported: []string{"mcp:read", "mcp:write"},
	}}, config.Auth{AuthorizationServers: []config.AuthorizationServer{{
		Issuer: "http://127.0.0.1:8092/as",
	}}})
	path := h.PathFor(&config.Route{Path: "/mcp"})
	if path != "/.well-known/oauth-protected-resource/mcp" {
		t.Fatal(path)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["resource"] != "http://127.0.0.1:8080/mcp" {
		t.Fatalf("%v", doc["resource"])
	}
	servers, _ := doc["authorization_servers"].([]any)
	if len(servers) != 1 || servers[0] != "http://127.0.0.1:8092/as" {
		t.Fatalf("%v", servers)
	}
	scopes, _ := doc["scopes_supported"].([]any)
	found := false
	for _, s := range scopes {
		if s == "mcp:read" {
			found = true
		}
	}
	if !found {
		t.Fatal(scopes)
	}
	methods, _ := doc["bearer_methods_supported"].([]any)
	if len(methods) != 1 || methods[0] != "header" {
		t.Fatalf("%v", methods)
	}
}

func TestMetadataMethodAndUnknownPath(t *testing.T) {
	h := resourcemeta.NewHandler([]config.Route{{
		Path:     "/mcp",
		Resource: "http://127.0.0.1:8080/mcp",
	}}, config.Auth{})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/.well-known/oauth-protected-resource/mcp", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatal(rr.Code)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/nope", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatal(rr.Code)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodHead, "/.well-known/oauth-protected-resource/mcp", nil))
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	if rr.Body.Len() != 0 {
		t.Fatalf("HEAD wrote %q", rr.Body.String())
	}
}

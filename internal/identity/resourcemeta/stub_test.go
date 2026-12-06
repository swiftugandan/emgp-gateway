package resourcemeta

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestNopHandler(t *testing.T) {
	h := NewHandler(nil, config.Auth{})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != 404 {
		t.Fatal(rr.Code)
	}
	if p := h.PathFor(&config.Route{Path: "/mcp"}); p != "/.well-known/oauth-protected-resource/mcp" {
		t.Fatal(p)
	}
	if p := h.PathFor(nil); p != "/.well-known/oauth-protected-resource" {
		t.Fatal(p)
	}
}

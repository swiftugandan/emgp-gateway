package pipeline_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

func TestMethodNotAllowed(t *testing.T) {
	c := newChain(t, pipeline.ChainOptions{Forwarder: &fakeForwarder{}})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatal(rr.Code)
	}
}

func TestReadTransportHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("MCP-Protocol-Version", "2026-07-28")
	r.Header.Set("Mcp-Method", "tools/list")
	r.Header.Set("Mcp-Name", "x")
	h := pipeline.ReadTransportHeaders(r)
	if !h.HasMethod || !h.HasName || !h.HasProtocolVersion {
		t.Fatalf("%+v", h)
	}
	if pipeline.ReadTransportHeaders(nil).HasMethod {
		t.Fatal("nil")
	}
}

func TestAuthenticateAuthorizeAdapters(t *testing.T) {
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			pipeline.AuthenticateStage{},
			pipeline.AuthorizeStage{},
		},
		Forwarder: &fakeForwarder{},
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)))
	if rr.Code != 200 {
		t.Fatal(rr.Body.String())
	}
}

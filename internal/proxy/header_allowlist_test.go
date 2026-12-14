package proxy_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
)

// CORE-11: x-mcp-header Region is forwarded as Mcp-Param-Region; unapproved,
// hop-by-hop and session headers must not reach upstream; a disagreeing
// Mcp-Param-Region must not override the argument.
func TestCORE11HeaderAllowlist(t *testing.T) {
	var (
		region, injected, session, te, proxyAuth string
	)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		region = r.Header.Get("Mcp-Param-Region")
		injected = r.Header.Get("X-Emgp-Injected")
		session = r.Header.Get("Mcp-Session-Id")
		te = r.Header.Get("Te")
		proxyAuth = r.Header.Get("Proxy-Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`))
	}))
	defer up.Close()

	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"header_probe","arguments":{"region":"core-11-west"}}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	httpReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	httpReq.Header.Set("Mcp-Param-Region", "core-11-west")
	httpReq.Header.Set("X-Emgp-Injected", "must-not-reach-upstream")
	httpReq.Header.Set("Mcp-Session-Id", "injected-session")
	httpReq.Header.Set("Proxy-Authorization", "Basic aW5qZWN0ZWQ=")
	httpReq.Header.Set("TE", "trailers")
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{HTTP: httpReq, Req: req}, true)
	if err != nil {
		t.Fatal(err)
	}
	if region != "core-11-west" {
		t.Fatalf("Mcp-Param-Region=%q", region)
	}
	if injected != "" {
		t.Fatalf("X-Emgp-Injected leaked: %q", injected)
	}
	if session != "" {
		t.Fatalf("Mcp-Session-Id leaked: %q", session)
	}
	if te != "" {
		t.Fatalf("TE leaked: %q", te)
	}
	if proxyAuth != "" {
		t.Fatalf("Proxy-Authorization leaked: %q", proxyAuth)
	}
}

func TestCORE11DisagreeingParamHeaderDoesNotOverrideArgument(t *testing.T) {
	var region string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		region = r.Header.Get("Mcp-Param-Region")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{}}`))
	}))
	defer up.Close()

	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"header_probe","arguments":{"region":"core-11-west"}}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	httpReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	httpReq.Header.Set("Mcp-Param-Region", "injected-override")
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{HTTP: httpReq, Req: req}, true)
	if err != nil {
		t.Fatal(err)
	}
	if region != "core-11-west" {
		t.Fatalf("client header overrode argument: %q", region)
	}
}

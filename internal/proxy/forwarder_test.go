package proxy_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
)

func TestInboundAuthorizationNeverReachesUpstream(t *testing.T) {
	var sawAuth, sawCookie string
	var mcpMethod, mcpName, proto string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		sawCookie = r.Header.Get("Cookie")
		mcpMethod = r.Header.Get("Mcp-Method")
		mcpName = r.Header.Get("Mcp-Name")
		proto = r.Header.Get("MCP-Protocol-Version")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`))
	}))
	defer up.Close()

	route := &config.Route{ID: "t", Path: "/mcp", Upstream: config.Upstream{URL: up.URL}}
	fwd, err := proxy.NewForwarder(route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo"}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	httpReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	httpReq.Header.Set("Authorization", "Bearer inbound-secret-token")
	httpReq.Header.Set("Cookie", "session=nope")
	httpReq.Header.Set("Mcp-Method", "tools/call")
	httpReq.Header.Set("Mcp-Name", "echo")
	httpReq.Header.Set("MCP-Protocol-Version", "2026-07-28")
	ex := &pipeline.Exchange{
		HTTP: httpReq,
		Req:  req,
		Transport: pipeline.TransportHeaders{
			Method: "tools/call", Name: "echo", ProtocolVersion: "2026-07-28",
			HasMethod: true, HasName: true, HasProtocolVersion: true,
		},
	}
	resp, err := fwd.Forward(context.Background(), ex, true)
	if err != nil {
		t.Fatal(err)
	}
	if sawAuth != "" {
		t.Fatalf("upstream saw Authorization %q", sawAuth)
	}
	if sawCookie != "" {
		t.Fatalf("upstream saw Cookie %q", sawCookie)
	}
	if mcpMethod != "tools/call" || mcpName != "echo" || proto != "2026-07-28" {
		t.Fatalf("transport headers method=%s name=%s proto=%s", mcpMethod, mcpName, proto)
	}
	if !strings.Contains(string(resp.Raw), `"ok":true`) {
		t.Fatalf("body %s", resp.Raw)
	}
}

func TestEventStreamNotBufferedWhenHookAsks(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, ": heartbeat\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = io.WriteString(w, "data: two\n\n")
	}))
	defer up.Close()
	route := &config.Route{Upstream: config.Upstream{URL: up.URL}}
	fwd, err := proxy.NewForwarder(route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"stream_sse"}}`))
	ex := &pipeline.Exchange{Req: req, HTTP: httptest.NewRequest(http.MethodPost, "/", nil)}
	resp, err := fwd.Forward(context.Background(), ex, true)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Stream == nil {
		t.Fatal("event-stream must stream even when buffer=true")
	}
	defer resp.Stream.Close()
	b, _ := io.ReadAll(resp.Stream)
	if !strings.Contains(string(b), "heartbeat") || !strings.Contains(string(b), "data: two") {
		t.Fatalf("stream %q", b)
	}
}

func TestStreamPassthrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: one\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = io.WriteString(w, "data: two\n\n")
	}))
	defer up.Close()
	route := &config.Route{Upstream: config.Upstream{URL: up.URL}}
	fwd, err := proxy.NewForwarder(route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	ex := &pipeline.Exchange{Req: req, HTTP: httptest.NewRequest(http.MethodPost, "/", nil)}
	resp, err := fwd.Forward(context.Background(), ex, false)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Stream == nil {
		t.Fatal("expected stream")
	}
	defer resp.Stream.Close()
	b, _ := io.ReadAll(resp.Stream)
	if !strings.Contains(string(b), "data: one") || !strings.Contains(string(b), "data: two") {
		t.Fatalf("stream %q", b)
	}
}

func TestNoRedirects(t *testing.T) {
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("redirect was followed")
	}))
	defer final.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL, http.StatusFound)
	}))
	defer up.Close()
	route := &config.Route{Upstream: config.Upstream{URL: up.URL}}
	fwd, err := proxy.NewForwarder(route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	ex := &pipeline.Exchange{Req: req}
	resp, err := fwd.Forward(context.Background(), ex, true)
	if err != nil {
		t.Fatal(err)
	}
	if resp.HTTPStatus != http.StatusFound {
		t.Fatalf("status %d", resp.HTTPStatus)
	}
}

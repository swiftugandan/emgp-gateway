package proxy_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
)

func TestNewForwarderRequiresURL(t *testing.T) {
	if _, err := proxy.NewForwarder(nil, nil, proxy.ForwarderOptions{}); err == nil {
		t.Fatal("nil route")
	}
	if _, err := proxy.NewForwarder(&config.Route{}, nil, proxy.ForwarderOptions{}); err == nil {
		t.Fatal("empty url")
	}
}

type failCred struct{}

func (failCred) Name() string { return "fail" }
func (failCred) Apply(context.Context, *http.Request, *identity.Principal) error {
	return errors.New("cred")
}

func TestCredentialApplyError(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, failCred{}, proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{Req: req}, true)
	if err == nil {
		t.Fatal("expected cred error")
	}
}

func TestNoneCredentialName(t *testing.T) {
	if proxy.NewNone().Name() != "none" {
		t.Fatal(proxy.NewNone().Name())
	}
}

func TestForwardMissingRequest(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer up.Close()
	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{}, true)
	if _, ok := gwerr.As(err); !ok {
		t.Fatalf("%v", err)
	}
}

func TestBufferedResponseTooLarge(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 64))
	}))
	defer up.Close()
	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, nil, proxy.ForwarderOptions{MaxResponseBytes: 8})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{Req: req}, true)
	ge, ok := gwerr.As(err)
	if !ok || ge.Reason != gwerr.ReasonUpstreamResponseTooLarge {
		t.Fatalf("%v", err)
	}
}

func TestUpstreamHeaderTimeout(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0"}`)
	}))
	defer up.Close()
	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{Timeout: config.Duration(20 * time.Millisecond)})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{Req: req}, true)
	ge, ok := gwerr.As(err)
	if !ok || (ge.Reason != gwerr.ReasonUpstreamTimeout && ge.Reason != gwerr.ReasonUpstreamUnavailable) {
		t.Fatalf("%v", err)
	}
}

func TestUpstreamUnavailable(t *testing.T) {
	fwd, err := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: "http://127.0.0.1:1"}}, proxy.NewNone(), proxy.ForwarderOptions{Timeout: config.Duration(50 * time.Millisecond)})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{Req: req}, true)
	ge, ok := gwerr.As(err)
	if !ok || (ge.Reason != gwerr.ReasonUpstreamUnavailable && ge.Reason != gwerr.ReasonUpstreamTimeout) {
		t.Fatalf("%v", err)
	}
}

func TestConnectionListedHeadersStripped(t *testing.T) {
	var sawExtra string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawExtra = r.Header.Get("X-Hop")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0"}`)
	}))
	defer up.Close()
	fwd, _ := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	httpReq := httptest.NewRequest(http.MethodPost, "/", nil)
	httpReq.Header.Set("Connection", "X-Hop")
	httpReq.Header.Set("X-Hop", "secret")
	_, err := fwd.Forward(context.Background(), &pipeline.Exchange{HTTP: httpReq, Req: req}, true)
	if err != nil {
		t.Fatal(err)
	}
	if sawExtra != "" {
		t.Fatalf("connection-listed header leaked: %q", sawExtra)
	}
}

func TestHopByHopAndConnectionNotForwarded(t *testing.T) {
	var sawConn, sawKeep string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawConn = r.Header.Get("Connection")
		sawKeep = r.Header.Get("Keep-Alive")
		w.Header().Set("Connection", "close")
		w.Header().Set("X-OK", "1")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0"}`)
	}))
	defer up.Close()
	fwd, _ := proxy.NewForwarder(&config.Route{Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`))
	httpReq := httptest.NewRequest(http.MethodPost, "/", nil)
	httpReq.Header.Set("Connection", "Keep-Alive")
	httpReq.Header.Set("Keep-Alive", "timeout=5")
	httpReq.Header.Set("X-Trace", "abc")
	resp, err := fwd.Forward(context.Background(), &pipeline.Exchange{HTTP: httpReq, Req: req}, true)
	if err != nil {
		t.Fatal(err)
	}
	if sawConn != "" || sawKeep != "" {
		t.Fatalf("hop-by-hop leaked conn=%q keep=%q", sawConn, sawKeep)
	}
	if resp.Header.Get("X-OK") != "1" {
		t.Fatal(resp.Header)
	}
	if resp.Header.Get("Connection") != "" {
		t.Fatal("connection on response")
	}
}

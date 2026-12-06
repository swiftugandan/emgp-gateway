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
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

func TestTraceparentOnUpstreamRequest(t *testing.T) {
	const inbound = "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"
	const fromCtx = "00-abcdefabcdefabcdefabcdefabcdefab-abcdefabcdefabcd-00"

	var got string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("traceparent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{}}`))
	}))
	defer up.Close()

	route := &config.Route{Upstream: config.Upstream{URL: up.URL}}
	fwd, err := proxy.NewForwarder(route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}

	httpReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	httpReq.Header.Set("traceparent", inbound)
	_, err = fwd.Forward(context.Background(), &pipeline.Exchange{HTTP: httpReq, Req: req}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != inbound {
		t.Fatalf("copied inbound %q", got)
	}

	got = ""
	httpReq = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	ctx := telemetry.WithTraceparent(context.Background(), fromCtx)
	_, err = fwd.Forward(ctx, &pipeline.Exchange{HTTP: httpReq, Req: req}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != fromCtx {
		t.Fatalf("context traceparent %q", got)
	}
}

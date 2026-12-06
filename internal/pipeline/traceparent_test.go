package pipeline_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

func TestTraceparentForwardedOrGenerated(t *testing.T) {
	var got []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("traceparent"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{}}`))
	}))
	defer up.Close()

	route := &config.Route{ID: "fixture", Path: "/mcp", Upstream: config.Upstream{URL: up.URL}}
	fwd, err := proxy.NewForwarder(route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, tr := telemetry.New(config.Telemetry{Metrics: true, Tracing: "w3c"})
	c := newChain(t, pipeline.ChainOptions{
		Forwarder: fwd,
		Metrics:   m,
		Tracer:    tr,
		Audit:     &recordingSink{},
	})

	const inbound = "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"
	send := func(tp string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list"))
		if tp != "" {
			req.Header.Set("traceparent", tp)
		}
		req = req.WithContext(pipeline.WithRoute(req.Context(), route))
		rr := httptest.NewRecorder()
		c.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status %d %s", rr.Code, rr.Body.String())
		}
	}
	send(inbound)
	send("")
	send("not-a-traceparent")

	if len(got) != 3 {
		t.Fatalf("upstream calls %d", len(got))
	}
	if got[0] != inbound {
		t.Fatalf("inbound not forwarded unchanged: %q", got[0])
	}
	gen := regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)
	if !gen.MatchString(got[1]) {
		t.Fatalf("missing header generated %q", got[1])
	}
	if got[1] == inbound {
		t.Fatal("generated traceparent collided with the inbound sample")
	}
	if !gen.MatchString(got[2]) || got[2] == "not-a-traceparent" {
		t.Fatalf("invalid header not replaced: %q", got[2])
	}
}

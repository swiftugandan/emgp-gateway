package pipeline_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

type errSink struct{}

func (errSink) Write(context.Context, audit.Event) error { return errors.New("audit disk") }
func (errSink) Close() error                             { return nil }

func scrapeMetrics(t *testing.T, m telemetry.Metrics) (string, string) {
	t.Helper()
	rr := httptest.NewRecorder()
	m.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	return rr.Header().Get("Content-Type"), rr.Body.String()
}

func TestMetricsScrapeAndRequestIncrement(t *testing.T) {
	m, tr := telemetry.New(config.Telemetry{Metrics: true, Tracing: "w3c"})
	route := &config.Route{ID: "fixture", Path: "/mcp"}
	c := newChain(t, pipeline.ChainOptions{
		Forwarder: &fakeForwarder{},
		Metrics:   m,
		Tracer:    tr,
		Audit:     &recordingSink{},
	})
	ct, body := scrapeMetrics(t, m)
	if !strings.Contains(ct, "text/plain") || !strings.Contains(ct, "version=0.0.4") {
		t.Fatalf("content-type %q", ct)
	}
	for _, name := range []string{
		"emgp_requests_total",
		"emgp_request_duration_seconds",
		"emgp_upstream_duration_seconds",
		"emgp_jwks_refresh_total",
		"emgp_audit_write_failures_total",
	} {
		if !strings.Contains(body, name) {
			t.Fatalf("missing %s\n%s", name, body)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list"))
	req = req.WithContext(pipeline.WithRoute(req.Context(), route))
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d %s", rr.Code, rr.Body.String())
	}
	_, body = scrapeMetrics(t, m)
	want := `emgp_requests_total{method="tools/list",outcome="allow",reason="",route="fixture"} 1`
	if !strings.Contains(body, want) {
		t.Fatalf("missing increment\n%s", body)
	}
	if !strings.Contains(body, `emgp_upstream_duration_seconds_count{route="fixture"} 1`) {
		t.Fatalf("upstream duration\n%s", body)
	}
	if !strings.Contains(body, `emgp_request_duration_seconds_count{method="tools/list",route="fixture"} 1`) {
		t.Fatalf("request duration\n%s", body)
	}
}

func TestAuditWriteFailureCounter(t *testing.T) {
	m, tr := telemetry.New(config.Telemetry{Metrics: true, Tracing: "none"})
	c := newChain(t, pipeline.ChainOptions{
		Forwarder: &fakeForwarder{},
		Metrics:   m,
		Tracer:    tr,
		Audit:     errSink{},
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list")))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rr.Code)
	}
	_, body := scrapeMetrics(t, m)
	if !strings.Contains(body, "emgp_audit_write_failures_total 1") {
		t.Fatalf("body\n%s", body)
	}
}

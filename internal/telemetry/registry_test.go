package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func scrape(m Metrics) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	m.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return rr
}

func TestRegistryPreRegistersPrometheusText(t *testing.T) {
	m, _ := New(config.Telemetry{Metrics: true, Tracing: "w3c"})
	rr := scrape(m)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	ct := rr.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/plain") || !strings.Contains(ct, "version=0.0.4") {
		t.Fatalf("content-type %q", ct)
	}
	body := rr.Body.String()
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
	if !strings.Contains(body, "emgp_audit_write_failures_total 0") {
		t.Fatalf("audit counter not zero\n%s", body)
	}
	if !strings.Contains(body, "# TYPE emgp_jwks_refresh_total counter") {
		t.Fatalf("jwks family missing\n%s", body)
	}
	if strings.Contains(body, "emgp_jwks_refresh_total{") {
		t.Fatalf("jwks should stay at zero with no series\n%s", body)
	}
}

func TestRegistryCounterAndHistogram(t *testing.T) {
	m, _ := New(config.Telemetry{Metrics: true})
	m.Counter(metricRequests, helpRequests, "route", "method", "outcome", "reason").
		Add(1, "fixture", "tools/list", "allow", "")
	m.Histogram(metricRequestDuration, helpRequestDuration, nil, "route", "method").
		Observe(0.01, "fixture", "tools/list")
	m.Histogram(metricUpstreamDuration, helpUpstreamDuration, nil, "route").
		Observe(0.002, "fixture")
	body := scrape(m).Body.String()
	want := `emgp_requests_total{method="tools/list",outcome="allow",reason="",route="fixture"} 1`
	if !strings.Contains(body, want) {
		t.Fatalf("missing %s\n%s", want, body)
	}
	if !strings.Contains(body, `emgp_request_duration_seconds_count{method="tools/list",route="fixture"} 1`) {
		t.Fatalf("duration count\n%s", body)
	}
	if !strings.Contains(body, `emgp_request_duration_seconds_bucket{le="+Inf",method="tools/list",route="fixture"} 1`) {
		t.Fatalf("bucket\n%s", body)
	}
	if !strings.Contains(body, `emgp_upstream_duration_seconds_count{route="fixture"} 1`) {
		t.Fatalf("upstream\n%s", body)
	}
}

func TestMetricsDisabledIsNoop(t *testing.T) {
	m, tr := New(config.Telemetry{Metrics: false, Tracing: "w3c"})
	m.Counter(metricRequests, helpRequests, "route").Add(1, "fixture")
	body := scrape(m).Body.String()
	if strings.Contains(body, "emgp_requests_total{") {
		t.Fatalf("noop metrics recorded\n%s", body)
	}
	ctx, sp := tr.Start(context.Background(), "pipeline")
	sp.SetAttr("k", "v")
	sp.End(nil)
	if _, ok := TraceparentFromContext(ctx); !ok {
		t.Fatal("w3c tracer did not store traceparent")
	}
}

func TestRegistryConcurrentAddAndScrape(t *testing.T) {
	m, _ := New(config.Telemetry{Metrics: true})
	c := m.Counter(metricRequests, helpRequests, "route", "method", "outcome", "reason")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				c.Add(1, "r", "m", "allow", "")
				_ = scrape(m)
			}
		}()
	}
	wg.Wait()
	body := scrape(m).Body.String()
	if !strings.Contains(body, `emgp_requests_total{method="m",outcome="allow",reason="",route="r"} 400`) {
		t.Fatalf("body\n%s", body)
	}
}

func TestLabelEscaping(t *testing.T) {
	m, _ := New(config.Telemetry{Metrics: true})
	m.Counter(metricJWKSRefresh, helpJWKSRefresh, "issuer", "result").Add(1, "http://as/\"x\"", "ok\n")
	body := scrape(m).Body.String()
	if !strings.Contains(body, `issuer="http://as/\"x\"",result="ok\n"`) &&
		!strings.Contains(body, `result="ok\n",issuer="http://as/\"x\""`) {
		t.Fatalf("escape\n%s", body)
	}
}

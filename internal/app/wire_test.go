package app_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/app"
	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestNewCallsEveryConstructor(t *testing.T) {
	cfg := &config.Config{
		Listen:   config.Listen{Addr: "127.0.0.1:8080"},
		Protocol: config.Protocol{SupportedVersions: []string{"2026-07-28"}},
		Limits:   config.Limits{MaxRequestBytes: 1 << 20, MaxResponseBytes: 8 << 20},
		Servers: []config.Route{{
			ID:       "fixture",
			Path:     "/mcp",
			Resource: "http://127.0.0.1:8080/mcp",
			Upstream: config.Upstream{URL: "http://127.0.0.1:8091/mcp"},
		}},
		Log: config.Log{Level: "info", Format: "json"},
	}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.Handler() == nil {
		t.Fatal("nil handler")
	}
	if a.Chains["/mcp"] == nil {
		t.Fatal("missing /mcp chain")
	}
	if a.Metadata == nil || a.Metadata.PathFor(&cfg.Servers[0]) == "" {
		t.Fatal("metadata handler")
	}
	if a.TaskStore == nil || a.CursorSealer == nil {
		t.Fatal("extension constructors")
	}
	if a.AuditReader() == nil {
		t.Fatal("audit reader")
	}
}

func TestAuditReaderTypeAssert(t *testing.T) {
	var a *app.App
	if a.AuditReader() != nil {
		t.Fatal("nil app")
	}
	a = &app.App{}
	if a.AuditReader() != nil {
		t.Fatal("nil sink")
	}
	a.Audit = audit.NewStdoutSink(&bytes.Buffer{})
	if a.AuditReader() != nil {
		t.Fatal("stdout sink is not a reader")
	}
}

func TestMetricsHandlerPrometheusText(t *testing.T) {
	cfg := &config.Config{
		Listen:   config.Listen{Addr: "127.0.0.1:8080"},
		Protocol: config.Protocol{SupportedVersions: []string{"2026-07-28"}},
		Limits:   config.Limits{MaxRequestBytes: 1 << 20, MaxResponseBytes: 8 << 20},
		Servers: []config.Route{{
			ID:       "fixture",
			Path:     "/mcp",
			Resource: "http://127.0.0.1:8080/mcp",
			Upstream: config.Upstream{URL: "http://127.0.0.1:8091/mcp"},
		}},
		Telemetry: config.Telemetry{Metrics: true, Tracing: "w3c"},
		Log:       config.Log{Level: "info", Format: "json"},
	}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	rr := httptest.NewRecorder()
	a.MetricsHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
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
}

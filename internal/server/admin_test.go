package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/server"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

func TestAdminMetricsScrape(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	cfg := testConfig(t, up.URL())
	cfg.Telemetry.Metrics = true
	srv := newTestServer(t, cfg, "")
	ts := httptest.NewServer(srv.AdminHandler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/plain") || !strings.Contains(ct, "version=0.0.4") {
		t.Fatalf("content-type %q", ct)
	}
	text := string(body)
	for _, name := range []string{
		"emgp_requests_total",
		"emgp_request_duration_seconds",
		"emgp_upstream_duration_seconds",
		"emgp_jwks_refresh_total",
		"emgp_audit_write_failures_total",
	} {
		if !strings.Contains(text, name) {
			t.Fatalf("missing %s\n%s", name, text)
		}
	}
}

func TestAdminStatusReloadAndMetrics(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	dir := t.TempDir()
	cfg := testConfig(t, up.URL())
	path := filepath.Join(dir, "gw.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := testConfig(t, up.URL())
	srv := newTestServer(t, loaded, path)
	ts := httptest.NewServer(srv.AdminHandler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/admin/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if !json.Valid(body) {
		t.Fatal(string(body))
	}

	resp, err = http.Get(ts.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}

	resp, err = http.Post(ts.URL+"/admin/v1/reload", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/admin/v1/reload")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatal(resp.StatusCode)
	}
}

func TestAdminGuardUsesPeerNotHost(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	const envName = "EMGP_ADMIN_TOKEN"
	t.Setenv(envName, "admin-test-token")
	cfg := testConfig(t, up.URL())
	srv := newTestServer(t, cfg, "")
	cfg.Admin.TokenEnv = envName
	cfg.Admin.TLSCertFile = "admin.crt"
	cfg.Admin.TLSKeyFile = "admin.key"
	h := srv.AdminHandler()

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9090/admin/v1/status", nil)
	req.Host = "127.0.0.1:9090"
	req.RemoteAddr = "203.0.113.10:54321"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("spoofed Host from a public peer: got %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9090/admin/v1/status", nil)
	req.Host = "127.0.0.1:9090"
	req.RemoteAddr = "203.0.113.10:54321"
	req.Header.Set("Authorization", "Bearer admin-test-token")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public peer with bearer: got %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://example.invalid/admin/v1/status", nil)
	req.Host = "example.invalid"
	req.RemoteAddr = "127.0.0.1:54321"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback peer: got %d, want 200", rec.Code)
	}
}

func TestRunCancels(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	cfg := testConfig(t, up.URL())
	cfg.Listen.Addr = "127.0.0.1:0"
	cfg.Admin.Addr = "127.0.0.1:0"
	srv := newTestServer(t, cfg, "")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := srv.Run(ctx)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		// Shutdown after cancel is success (nil).
		t.Log(err)
	}
}

func TestNilGatewayRejected(t *testing.T) {
	if _, err := server.New(testConfig(t, "http://127.0.0.1:9/mcp"), nil, server.Options{}); err == nil {
		t.Fatal("expected nil gateway error")
	}
}

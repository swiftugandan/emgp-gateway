package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/app"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/server"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

func newTestServer(t *testing.T, cfg *config.Config, cfgPath string) *server.Server {
	t.Helper()
	gw, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(cfg, gw, server.Options{
		ConfigPath: cfgPath,
		Build: func(c *config.Config) (server.Gateway, error) {
			return app.New(c)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func testConfig(t *testing.T, upstream string) *config.Config {
	t.Helper()
	raw := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:0"},
  "admin": {"addr": "127.0.0.1:0"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "UPSTREAM", "credential": {"type": "none"}}
  }]
}`
	raw = strings.Replace(raw, "UPSTREAM", upstream, 1)
	cfg, err := config.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestHealthAndReadyTCPOnly(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	posted := 0
	up.Handler = func(w http.ResponseWriter, r *http.Request) {
		posted++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}
	cfg := testConfig(t, up.URL())
	srv := newTestServer(t, cfg, "")
	ts := httptest.NewServer(srv.PublicHandler())
	defer ts.Close()

	health, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer health.Body.Close()
	if health.StatusCode != 200 {
		t.Fatalf("health %d", health.StatusCode)
	}
	ready, err := http.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Body.Close()
	if ready.StatusCode != 200 {
		b, _ := io.ReadAll(ready.Body)
		t.Fatalf("ready %d %s", ready.StatusCode, b)
	}
	if posted != 0 {
		t.Fatal("readyz posted to upstream /mcp")
	}
}

func TestMCPPassthroughAndAuthHeaderStripped(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	up.Handler = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("upstream saw Authorization")
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
	cfg := testConfig(t, up.URL())
	srv := newTestServer(t, cfg, "")
	ts := httptest.NewServer(srv.PublicHandler())
	defer ts.Close()

	body := `{"jsonrpc":"2.0","id":"core-04-fidelity-id","method":"tools/call","params":{"name":"echo","arguments":{"value":"emgp-fidelity-7f24d6"}}}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer inbound-secret-token")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", "echo")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	if env["id"] != "core-04-fidelity-id" {
		t.Fatalf("id %v", env["id"])
	}
}

func TestGracefulShutdown(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	cfg := testConfig(t, up.URL())
	srv := newTestServer(t, cfg, "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.ServePublic(ctx, ln) }()
	time.Sleep(20 * time.Millisecond)
	shutCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://" + ln.Addr().String() + "/readyz")
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Fatal("readyz still 200 after shutdown")
		}
	}
}

func TestReloadKeepsLastGood(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	dir := t.TempDir()
	goodPath := filepath.Join(dir, "gw.json")
	cfg := testConfig(t, up.URL())
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(goodPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(goodPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, loaded, goodPath)
	if err := os.WriteFile(goodPath, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := srv.Reload(); err == nil {
		t.Fatal("expected reload failure")
	}
}

func TestRequestTooLargeOnServer(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	cfg := testConfig(t, up.URL())
	cfg.Limits.MaxRequestBytes = 64
	srv := newTestServer(t, cfg, "")
	ts := httptest.NewServer(srv.PublicHandler())
	defer ts.Close()
	body := `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"value":"` + strings.Repeat("x", 200) + `"}}`
	resp, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if up.RequestCount() != 0 {
		t.Fatal("oversized request reached upstream")
	}
}

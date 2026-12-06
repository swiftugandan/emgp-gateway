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
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/server"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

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

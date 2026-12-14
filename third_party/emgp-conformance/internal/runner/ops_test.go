package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/fixture"
	"github.com/emgp-project/conformance/internal/report"
)

func TestROUTE02RejectsReplayAfterSideEffect(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-02")
	requireStatus(t, got, "ROUTE-02", "PASS")
}

func TestROUTE02FailsWhenGatewayReplays(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(retryOnce(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-02")
	requireStatus(t, got, "ROUTE-02", "FAIL")
}

func TestROUTE02FailsWhenGatewayDoesNotForward(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(echoStub()))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-02")
	requireStatus(t, got, "ROUTE-02", "FAIL")
}

func TestOBS03FailClosedMatchesDeclaredMode(t *testing.T) {
	dir := t.TempDir()
	down := filepath.Join(dir, "audit.down")
	failHook := writeHook(t, dir, "audit-fail", "touch '"+down+"'")
	restoreHook := writeHook(t, dir, "audit-restore", "rm -f '"+down+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(auditAware(t, upstream.URL, down, true)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_AUDIT_FAIL", failHook)
	t.Setenv("EMGP_HOOK_AUDIT_RESTORE", restoreHook)
	hooks := &config.Hooks{
		AuditFailCommandEnv:    "EMGP_HOOK_AUDIT_FAIL",
		AuditRestoreCommandEnv: "EMGP_HOOK_AUDIT_RESTORE",
		AuditOnFailure:         "fail_closed",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OBS-03")
	requireStatus(t, got, "OBS-03", "PASS")
}

func TestOBS03FailOpenMatchesDeclaredMode(t *testing.T) {
	dir := t.TempDir()
	down := filepath.Join(dir, "audit.down")
	failHook := writeHook(t, dir, "audit-fail", "touch '"+down+"'")
	restoreHook := writeHook(t, dir, "audit-restore", "rm -f '"+down+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(auditAware(t, upstream.URL, down, false)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_AUDIT_FAIL", failHook)
	t.Setenv("EMGP_HOOK_AUDIT_RESTORE", restoreHook)
	hooks := &config.Hooks{
		AuditFailCommandEnv:    "EMGP_HOOK_AUDIT_FAIL",
		AuditRestoreCommandEnv: "EMGP_HOOK_AUDIT_RESTORE",
		AuditOnFailure:         "fail_open",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OBS-03")
	requireStatus(t, got, "OBS-03", "PASS")
}

func TestOBS03FailOpenFailsWhenGatewayCloses(t *testing.T) {
	dir := t.TempDir()
	down := filepath.Join(dir, "audit.down")
	failHook := writeHook(t, dir, "audit-fail", "touch '"+down+"'")
	restoreHook := writeHook(t, dir, "audit-restore", "rm -f '"+down+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(auditAware(t, upstream.URL, down, true)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_AUDIT_FAIL", failHook)
	t.Setenv("EMGP_HOOK_AUDIT_RESTORE", restoreHook)
	hooks := &config.Hooks{
		AuditFailCommandEnv:    "EMGP_HOOK_AUDIT_FAIL",
		AuditRestoreCommandEnv: "EMGP_HOOK_AUDIT_RESTORE",
		AuditOnFailure:         "fail_open",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OBS-03")
	requireStatus(t, got, "OBS-03", "FAIL")
}

func TestOBS03FailClosedFailsWhenGatewayKeepsSucceeding(t *testing.T) {
	dir := t.TempDir()
	failHook := writeHook(t, dir, "audit-fail", "true")
	restoreHook := writeHook(t, dir, "audit-restore", "true")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_AUDIT_FAIL", failHook)
	t.Setenv("EMGP_HOOK_AUDIT_RESTORE", restoreHook)
	hooks := &config.Hooks{
		AuditFailCommandEnv:    "EMGP_HOOK_AUDIT_FAIL",
		AuditRestoreCommandEnv: "EMGP_HOOK_AUDIT_RESTORE",
		AuditOnFailure:         "fail_closed",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OBS-03")
	requireStatus(t, got, "OBS-03", "FAIL")
}

func TestOBS03SkipsWhenHooksAreMissing(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "OBS-03")
	requireStatus(t, got, "OBS-03", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("missing audit hooks must never PASS OBS-03: %+v", got.Counts)
	}
}

func TestOPS01KeepsLastKnownGood(t *testing.T) {
	dir := t.TempDir()
	poison := filepath.Join(dir, "invalid.reload")
	reloadHook := writeHook(t, dir, "reload-invalid", "touch '"+poison+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(lastKnownGood(t, upstream.URL, poison)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_CONFIG_RELOAD_INVALID", reloadHook)
	hooks := &config.Hooks{ConfigReloadInvalidCommandEnv: "EMGP_HOOK_CONFIG_RELOAD_INVALID"}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OPS-01")
	requireStatus(t, got, "OPS-01", "PASS")
}

func TestOPS01FailsWhenInvalidConfigIsApplied(t *testing.T) {
	dir := t.TempDir()
	poison := filepath.Join(dir, "invalid.reload")
	reloadHook := writeHook(t, dir, "reload-invalid", "touch '"+poison+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(appliesInvalidConfig(t, upstream.URL, poison)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_CONFIG_RELOAD_INVALID", reloadHook)
	hooks := &config.Hooks{ConfigReloadInvalidCommandEnv: "EMGP_HOOK_CONFIG_RELOAD_INVALID"}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OPS-01")
	requireStatus(t, got, "OPS-01", "FAIL")
}

func TestOPS01SkipsWhenHookIsMissing(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "OPS-01")
	requireStatus(t, got, "OPS-01", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("missing reload hook must never PASS OPS-01: %+v", got.Counts)
	}
}

func TestOPS01FailsWhenGatewayNeverServed(t *testing.T) {
	dir := t.TempDir()
	reloadHook := writeHook(t, dir, "reload-invalid", "true")
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_CONFIG_RELOAD_INVALID", reloadHook)
	hooks := &config.Hooks{ConfigReloadInvalidCommandEnv: "EMGP_HOOK_CONFIG_RELOAD_INVALID"}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "OPS-01")
	requireStatus(t, got, "OPS-01", "FAIL")
}

func runSelected(t *testing.T, endpoint, control string, hooks *config.Hooks, ids ...string) report.Report {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		ProfileVersion: "0.3.0",
		Gateway:        config.Gateway{Name: "test shim", Endpoint: endpoint, ProtocolVersion: "2026-07-28", Timeout: "3s"},
		Fixture:        config.Fixture{ControlURL: control},
		Run:            config.Run{Include: ids, ReportPath: filepath.Join(tmp, "report.json")},
	}
	if hooks != nil {
		cfg.Hooks = *hooks
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validation: %v", err)
	}
	got, err := New(cfg, "test").Run(context.Background())
	if err != nil {
		t.Fatalf("runner returned error: %v", err)
	}
	return got
}

func requireStatus(t *testing.T, got report.Report, id, want string) {
	t.Helper()
	for _, result := range got.Tests {
		if result.ID != id {
			continue
		}
		if result.Status != want {
			t.Fatalf("%s: want %s, got %s (%s)", id, want, result.Status, result.Message)
		}
		return
	}
	t.Fatalf("test %s missing from report", id)
}

func protocolGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/mcp" {
			http.NotFound(w, req)
			return
		}
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var body map[string]any
		if err := json.Unmarshal(payload, &body); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		method := fmt.Sprint(body["method"])
		params, _ := body["params"].(map[string]any)
		meta, _ := params["_meta"].(map[string]any)
		requestedVersion := fmt.Sprint(meta["io.modelcontextprotocol/protocolVersion"])
		if req.Header.Get("MCP-Protocol-Version") != requestedVersion {
			writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
			return
		}
		if requestedVersion != "2026-07-28" {
			writeJSONRPCError(w, body["id"], -32022, "Unsupported protocol version", map[string]any{"supported": []string{"2026-07-28"}, "requested": requestedVersion})
			return
		}
		if req.Header.Get("Mcp-Method") != method {
			writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
			return
		}
		if method == "tools/call" && req.Header.Get("Mcp-Name") != fmt.Sprint(params["name"]) {
			writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(payload))
		next.ServeHTTP(w, req)
	})
}

func forwardTo(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	upstreamURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	return httputil.NewSingleHostReverseProxy(upstreamURL)
}

func retryOnce(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	upstreamURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		try := func() (*http.Response, error) {
			out, err := http.NewRequestWithContext(req.Context(), http.MethodPost, upstreamURL.String()+"/mcp", bytes.NewReader(payload))
			if err != nil {
				return nil, err
			}
			out.Header = req.Header.Clone()
			return client.Do(out)
		}
		resp, err := try()
		if err != nil {
			resp, err = try()
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

func echoStub() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		var body map[string]any
		if err := json.Unmarshal(payload, &body); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		params, _ := body["params"].(map[string]any)
		args, _ := params["arguments"].(map[string]any)
		value, _ := args["value"].(string)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": body["id"],
			"result": map[string]any{"resultType": "complete", "content": []any{map[string]any{"type": "text", "text": value}}},
		})
	})
}

func auditAware(t *testing.T, rawURL, downFile string, failClosed bool) http.Handler {
	t.Helper()
	proxy := forwardTo(t, rawURL)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, err := os.Stat(downFile); err == nil {
			if failClosed {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0", "id": nil,
					"error": map[string]any{"code": -32000, "message": "audit_unavailable"},
				})
				return
			}
		}
		proxy.ServeHTTP(w, req)
	})
}

func lastKnownGood(t *testing.T, rawURL, _ string) http.Handler {
	t.Helper()
	return forwardTo(t, rawURL)
}

func appliesInvalidConfig(t *testing.T, rawURL, poisonFile string) http.Handler {
	t.Helper()
	proxy := forwardTo(t, rawURL)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, err := os.Stat(poisonFile); err == nil {
			http.Error(w, "invalid config applied", http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, req)
	})
}

func writeHook(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\nset -e\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

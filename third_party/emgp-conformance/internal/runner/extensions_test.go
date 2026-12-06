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
	"strings"
	"testing"

	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/fixture"
)

func TestExtensionConformanceAgainstReferenceShim(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	reverseProxy := httputil.NewSingleHostReverseProxy(upstreamURL)
	proxy := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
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
		if method == "resources/read" && req.Header.Get("Mcp-Name") != fmt.Sprint(params["uri"]) {
			writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
			return
		}
		if strings.HasPrefix(method, "tasks/") && req.Header.Get("Mcp-Name") != fmt.Sprint(params["taskId"]) {
			writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
			return
		}
		if method == "resources/read" && strings.Contains(fmt.Sprint(params["uri"]), "../") {
			writeJSONRPCError(w, body["id"], -32602, "Invalid resource URI", nil)
			return
		}
		if req.Header.Get("Authorization") == "Bearer other-token" && (method == "tasks/get" || method == "events/poll") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(payload))
		reverseProxy.ServeHTTP(w, req)
	})
	gateway := httptest.NewServer(proxy)
	defer gateway.Close()

	t.Setenv("EMGP_OWNER_TOKEN", "owner-token")
	t.Setenv("EMGP_OTHER_TOKEN", "other-token")
	tmp := t.TempDir()
	cfg := config.Config{
		ProfileVersion: "0.3.0",
		Gateway: config.Gateway{
			Name: "Reference extension shim", Endpoint: gateway.URL + "/mcp", ProtocolVersion: "2026-07-28", Timeout: "3s",
			BearerTokenEnv: "EMGP_OWNER_TOKEN", SecondaryBearerTokenEnv: "EMGP_OTHER_TOKEN",
		},
		Fixture:      config.Fixture{ControlURL: upstream.URL + "/__control"},
		Expectations: config.Expectations{ExpectCrossPrincipalTaskDenied: true, ExpectCrossPrincipalEventDenied: true},
		Run: config.Run{
			Include:    []string{"TASK-01", "TASK-02", "SKILL-01", "SKILL-02", "APP-01", "CORE-18", "EVENT-01", "EVENT-02"},
			ReportPath: filepath.Join(tmp, "extensions.json"),
			JUnitPath:  filepath.Join(tmp, "extensions.xml"),
		},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validation: %v", err)
	}
	r := New(cfg, "test")
	got, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("runner returned error: %v", err)
	}
	if got.Counts.Pass != 8 || got.Counts.Fail != 0 || got.Counts.Error != 0 || got.Counts.Skip != 0 {
		for _, result := range got.Tests {
			t.Logf("%s %s: %s", result.Status, result.ID, result.Message)
		}
		t.Fatalf("unexpected extension results: %+v", got.Counts)
	}
	if got.Outcome != "selected-tests-passed" {
		t.Fatalf("expected selected-tests-passed outcome, got %q", got.Outcome)
	}
	if _, err := os.Stat(cfg.Run.ReportPath); err != nil {
		t.Fatalf("JSON report missing: %v", err)
	}
	if _, err := os.Stat(cfg.Run.JUnitPath); err != nil {
		t.Fatalf("JUnit report missing: %v", err)
	}
}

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
	"github.com/emgp-project/conformance/internal/suite"
)

func TestRunnerCoreProtocolCasesAgainstReferenceShim(t *testing.T) {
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
		if req.Header.Get("Mcp-Method") != method || (method == "tools/call" && req.Header.Get("Mcp-Name") != fmt.Sprint(params["name"])) {
			writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(payload))
		reverseProxy.ServeHTTP(w, req)
	})
	gateway := httptest.NewServer(proxy)
	defer gateway.Close()

	tmp := t.TempDir()
	cfg := config.Config{
		ProfileVersion: "0.3.0",
		Gateway:        config.Gateway{Name: "Reference shim", Endpoint: gateway.URL + "/mcp", ProtocolVersion: "2026-07-28", Timeout: "3s"},
		Fixture:        config.Fixture{ControlURL: upstream.URL + "/__control"},
		Expectations:   config.Expectations{ServerInfoName: "emgp-fixture", RequireServerInfo: true, RequiredCapabilityPaths: []string{"tools"}},
		Run:            config.Run{Include: []string{"CORE-01", "CORE-02", "CORE-04", "CORE-05", "CORE-08", "CORE-13", "CORE-14", "CORE-15", "CORE-16", "CORE-17"}, ReportPath: filepath.Join(tmp, "report.json"), JUnitPath: filepath.Join(tmp, "report.xml")},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validation: %v", err)
	}
	r := New(cfg, "test")
	got, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("runner returned error: %v", err)
	}
	if got.Counts.Pass != 10 || got.Counts.Fail != 0 || got.Counts.Error != 0 || got.Counts.Skip != 0 {
		t.Fatalf("unexpected results: %+v", got.Counts)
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

func writeJSONRPCError(w http.ResponseWriter, id any, code int, message string, data map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	protocolErr := map[string]any{"code": code, "message": message}
	if data != nil {
		protocolErr["data"] = data
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0", "id": id,
		"error": protocolErr,
	})
}

func TestEveryRunnableCatalogEntryHasAHandler(t *testing.T) {
	r := &Runner{}
	handlers := r.handlers()
	for _, testCase := range suite.Catalog() {
		if testCase.Automation == "planned" {
			continue
		}
		if handlers[testCase.ID] == nil {
			t.Errorf("catalog marks %s %s but no runner handler is registered", testCase.ID, testCase.Automation)
		}
	}
}

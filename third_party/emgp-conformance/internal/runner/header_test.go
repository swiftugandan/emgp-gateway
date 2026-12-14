package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/fixture"
)

func TestCORE11PassesAllowlistShim(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(headerAllowlist(t, upstream.URL, true, true, false))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-11")
	requireStatus(t, got, "CORE-11", "PASS")
}

func TestCORE11FailsWhenUnapprovedHeadersAreForwarded(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-11")
	requireStatus(t, got, "CORE-11", "FAIL")
}

func TestCORE11FailsWhenGatewayDoesNotForward(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(echoStub()))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-11")
	requireStatus(t, got, "CORE-11", "FAIL")
}

func TestCORE11FailsWhenParamHeaderOverridesArgument(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(headerAllowlist(t, upstream.URL, true, false, false))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-11")
	requireStatus(t, got, "CORE-11", "FAIL")
}

func TestCORE11FailsWhenAllowlistedParamIsDropped(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(headerAllowlist(t, upstream.URL, true, false, true))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-11")
	requireStatus(t, got, "CORE-11", "FAIL")
}

func TestCORE11SkipsWithoutFixtureControl(t *testing.T) {
	gateway := httptest.NewServer(protocolGate(echoStub()))
	defer gateway.Close()

	tmp := t.TempDir()
	cfg := config.Config{
		ProfileVersion: "0.3.0",
		Gateway:        config.Gateway{Name: "test shim", Endpoint: gateway.URL + "/mcp", ProtocolVersion: "2026-07-28", Timeout: "3s"},
		Run:            config.Run{Include: []string{"CORE-11"}, ReportPath: filepath.Join(tmp, "report.json")},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validation: %v", err)
	}
	got, err := New(cfg, "test").Run(context.Background())
	if err != nil {
		t.Fatalf("runner returned error: %v", err)
	}
	requireStatus(t, got, "CORE-11", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("missing fixture control must never PASS CORE-11: %+v", got.Counts)
	}
}

func headerAllowlist(t *testing.T, rawURL string, stripUnapproved, validateParam, dropAllowlisted bool) http.Handler {
	t.Helper()
	proxy := forwardTo(t, rawURL)
	return protocolGate(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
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
		if validateParam && fmt.Sprint(body["method"]) == "tools/call" && fmt.Sprint(params["name"]) == headerProbeTool {
			args, _ := params["arguments"].(map[string]any)
			region, _ := args["region"].(string)
			got := req.Header.Get(headerProbeRegionHeader)
			if region != "" && got != region {
				writeJSONRPCError(w, body["id"], -32020, "HeaderMismatch", nil)
				return
			}
		}
		if stripUnapproved {
			req.Header.Del("X-Emgp-Injected")
			req.Header.Del("Mcp-Session-Id")
			req.Header.Del("Proxy-Authorization")
			req.Header.Del("Te")
		}
		if dropAllowlisted {
			req.Header.Del(headerProbeRegionHeader)
		}
		req.Body = io.NopCloser(bytes.NewReader(payload))
		proxy.ServeHTTP(w, req)
	}))
}

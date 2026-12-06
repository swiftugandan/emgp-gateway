package apps_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/app"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/ext/events"
	"github.com/swiftugandan/emgp-gateway/internal/ext/skills"
	"github.com/swiftugandan/emgp-gateway/internal/ext/tasks"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

const dashboardHTML = `<!doctype html><html><head><title>EMGP fixture</title></head><body><main id="emgp-app-resource-integrity">Fixture dashboard</main></body></html>`

const uiURI = "ui://emgp-fixture/dashboard"

// toolsListRaw keeps significant whitespace. A hook that re-encodes the
// result object will compact it and fail the byte comparison.
const toolsListRaw = `{
  "jsonrpc": "2.0",
  "id": "app-01-tools-list",
  "result": {
    "resultType": "complete",
    "tools": [
      {
        "name": "show_dashboard",
        "description": "Returns a UI-enabled fixture tool.",
        "inputSchema": {"type": "object", "properties": {}},
        "_meta": {
          "ui": {
            "resourceUri": "ui://emgp-fixture/dashboard",
            "visibility": ["model", "app"]
          }
        }
      }
    ]
  }
}`

const resourceReadRaw = `{
  "jsonrpc": "2.0",
  "id": "app-01-resource-read",
  "result": {
    "resultType": "complete",
    "contents": [
      {
        "uri": "ui://emgp-fixture/dashboard",
        "mimeType": "text/html;profile=mcp-app",
        "text": "<!doctype html><html><head><title>EMGP fixture</title></head><body><main id=\"emgp-app-resource-integrity\">Fixture dashboard</main></body></html>",
        "_meta": {
          "ui": {
            "csp": {"connectDomains": [], "resourceDomains": []},
            "prefersBorder": true
          }
        }
      }
    ]
  }
}`

func TestCHooksDoNotApplyToAppMethods(t *testing.T) {
	list, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	read, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":"1","method":"resources/read","params":{"uri":"ui://emgp-fixture/dashboard"}}`))
	if err != nil {
		t.Fatal(err)
	}
	rec := tasks.NewRecorder(tasks.NewMemoryStore(1, time.Now), time.Hour)
	seal := events.NewSealHook(nil)
	for _, ex := range []*pipeline.Exchange{{Req: list}, {Req: read}} {
		if rec.Applies(ex) {
			t.Fatalf("task recorder must not apply to %s", ex.Req.Method)
		}
		if seal.Applies(ex) {
			t.Fatalf("cursor seal hook must not apply to %s", ex.Req.Method)
		}
	}
	if err := skills.CheckResourceURI(uiURI); err != nil {
		t.Fatalf("ui:// URI rejected: %v", err)
	}
}

func TestAppResourceBytesSurvivePipeline(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	up.Handler = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case bytes.Contains(body, []byte(`"tools/list"`)):
			_, _ = w.Write([]byte(toolsListRaw))
		case bytes.Contains(body, []byte(`"resources/read"`)):
			_, _ = w.Write([]byte(resourceReadRaw))
		default:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":null,"result":{}}`))
		}
	}

	cfg := testConfig(t, up.URL())
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	listBody := `{"jsonrpc":"2.0","id":"app-01-tools-list","method":"tools/list","params":{}}`
	got := postMCP(t, srv.URL+"/mcp", listBody)
	if !bytes.Equal(got, []byte(toolsListRaw)) {
		t.Fatalf("tools/list re-encoded\n got: %s\nwant: %s", got, toolsListRaw)
	}
	assertToolUIMeta(t, got)

	readBody := `{"jsonrpc":"2.0","id":"app-01-resource-read","method":"resources/read","params":{"uri":"ui://emgp-fixture/dashboard"}}`
	got = postMCP(t, srv.URL+"/mcp", readBody)
	if !bytes.Equal(got, []byte(resourceReadRaw)) {
		t.Fatalf("resources/read re-encoded\n got: %s\nwant: %s", got, resourceReadRaw)
	}
	assertResourceFidelity(t, got)
}

func testConfig(t *testing.T, upstream string) *config.Config {
	t.Helper()
	raw := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:0"},
  "admin": {"addr": "127.0.0.1:0"},
  "protocol": {"supported_versions": ["2026-07-28"]},
  "limits": {"max_request_bytes": 1048576, "max_response_bytes": 8388608, "upstream_timeout": "5s", "shutdown_grace": "1s"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "UPSTREAM", "credential": {"type": "none"}},
    "extensions": {"ui": {"enabled": true}}
  }],
  "state": {"tasks": {"store": "memory", "max_ttl": "24h"}, "events": {"cursor_ttl": "24h"}},
  "audit": {"sink": "stdout", "on_failure": "fail_open"},
  "log": {"level": "error", "format": "text"}
}`
	raw = strings.Replace(raw, "UPSTREAM", upstream, 1)
	cfg, err := config.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func postMCP(t *testing.T, url, body string) []byte {
	t.Helper()
	var env struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Method", env.Method)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	if env.Method == "resources/read" {
		if uri, ok := env.Params["uri"].(string); ok {
			req.Header.Set("Mcp-Name", uri)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %s", resp.StatusCode, got)
	}
	return got
}

func assertToolUIMeta(t *testing.T, raw []byte) {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	tools := env["result"].(map[string]any)["tools"].([]any)
	tool := tools[0].(map[string]any)
	ui := tool["_meta"].(map[string]any)["ui"].(map[string]any)
	if ui["resourceUri"] != uiURI {
		t.Fatalf("resourceUri %v", ui["resourceUri"])
	}
	vis := ui["visibility"].([]any)
	if vis[0] != "model" || vis[1] != "app" {
		t.Fatalf("visibility %v", vis)
	}
}

func assertResourceFidelity(t *testing.T, raw []byte) {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	item := env["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)
	if item["uri"] != uiURI {
		t.Fatalf("uri %v", item["uri"])
	}
	if item["mimeType"] != "text/html;profile=mcp-app" {
		t.Fatalf("mime %v", item["mimeType"])
	}
	html, _ := item["text"].(string)
	if html != dashboardHTML {
		t.Fatalf("html bytes changed")
	}
	if !strings.Contains(html, "emgp-app-resource-integrity") {
		t.Fatal("integrity marker missing")
	}
	ui := item["_meta"].(map[string]any)["ui"].(map[string]any)
	if ui["prefersBorder"] != true {
		t.Fatal("prefersBorder")
	}
	if _, ok := ui["csp"].(map[string]any); !ok {
		t.Fatal("csp")
	}
}

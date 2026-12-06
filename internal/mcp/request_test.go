package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

func TestParseRequestRoundTripRaw(t *testing.T) {
	raw := []byte(`{"jsonrpc":"2.0","id":"core-04-fidelity-id","method":"tools/call","params":{"name":"echo","arguments":{"value":"x"}}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := req.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(raw) {
		t.Fatalf("Bytes mutated raw:\n%s\n%s", got, raw)
	}
	name, ok := req.StringParam("name")
	if !ok || name != "echo" {
		t.Fatalf("name %q %v", name, ok)
	}
}

func TestParseRequestRejectsBatch(t *testing.T) {
	_, err := mcp.ParseRequest([]byte(`[{"jsonrpc":"2.0","method":"tools/list"}]`))
	ge, ok := gwerr.As(err)
	if !ok || ge.Reason != gwerr.ReasonInvalidRequest {
		t.Fatalf("err %v", err)
	}
}

func TestParseRequestRejectsParamsArray(t *testing.T) {
	_, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":[]}`))
	ge, ok := gwerr.As(err)
	if !ok || ge.RPCCode != gwerr.RPCInvalidRequest {
		t.Fatalf("err %v", err)
	}
}

func TestNameParam(t *testing.T) {
	cases := map[string]string{
		"tools/call":     "name",
		"prompts/get":    "name",
		"resources/read": "uri",
		"tasks/get":      "taskId",
		"tasks/update":   "taskId",
		"tasks/cancel":   "taskId",
	}
	for method, want := range cases {
		got, req := mcp.NameParam(method)
		if !req || got != want {
			t.Errorf("%s: %q %v", method, got, req)
		}
	}
	for _, method := range []string{"skills/get", "events/poll", "tools/list", "skills/list"} {
		if _, req := mcp.NameParam(method); req {
			t.Errorf("%s must not require Mcp-Name", method)
		}
	}
}

func TestMetaProtocolVersion(t *testing.T) {
	raw := []byte(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := req.Meta()
	if err != nil {
		t.Fatal(err)
	}
	if meta.ProtocolVersion != "2026-07-28" {
		t.Fatalf("got %q", meta.ProtocolVersion)
	}
}

func TestSetParamMarksDirty(t *testing.T) {
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"cursor":"a"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := req.SetParam("cursor", "sealed"); err != nil {
		t.Fatal(err)
	}
	b, err := req.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	var params map[string]any
	if err := json.Unmarshal(top["params"], &params); err != nil {
		t.Fatal(err)
	}
	if params["cursor"] != "sealed" {
		t.Fatalf("params %+v", params)
	}
}

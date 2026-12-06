package mcp_test

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

func TestParseRequestEdges(t *testing.T) {
	cases := []struct {
		body string
		want gwerr.Reason
	}{
		{"", gwerr.ReasonInvalidRequest},
		{"true", gwerr.ReasonParseError},
		{`{"jsonrpc":"1.0","method":"x"}`, gwerr.ReasonInvalidRequest},
		{`{"method":"x"}`, gwerr.ReasonInvalidRequest},
		{`{"jsonrpc":"2.0"}`, gwerr.ReasonInvalidRequest},
		{`{"jsonrpc":"2.0","method":""}`, gwerr.ReasonInvalidRequest},
		{`{"jsonrpc":"2.0","method":"x"}{"jsonrpc":"2.0","method":"y"}`, gwerr.ReasonInvalidRequest},
		{`{"jsonrpc":2,"method":"x"}`, gwerr.ReasonInvalidRequest},
	}
	for _, tc := range cases {
		_, err := mcp.ParseRequest([]byte(tc.body))
		ge, ok := gwerr.As(err)
		if !ok || ge.Reason != tc.want {
			t.Errorf("%q: %v", tc.body, err)
		}
	}
}

func TestMetaAndSetParam(t *testing.T) {
	raw := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{"roots":{}}}}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	m, err := req.Meta()
	if err != nil || m.ProtocolVersion != "2026-07-28" || m.ClientCapabilities == nil {
		t.Fatalf("%+v %v", m, err)
	}
	if _, ok := req.StringParam("missing"); ok {
		t.Fatal("missing")
	}
	if _, ok := req.StringParam("_meta"); ok {
		t.Fatal("_meta is not a string")
	}
	if err := req.SetParam("cursor", "n1"); err != nil {
		t.Fatal(err)
	}
	b, err := req.Bytes()
	if err != nil || !strings.Contains(string(b), `"cursor":"n1"`) {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := (*mcp.Request)(nil).Bytes(); err == nil {
		t.Fatal("nil bytes")
	}
	if err := (*mcp.Request)(nil).SetParam("x", 1); err == nil {
		t.Fatal("nil set")
	}
	_, err = (*mcp.Request)(nil).Meta()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMetaInvalid(t *testing.T) {
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{"_meta":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := req.Meta(); err == nil {
		t.Fatal("expected meta error")
	}
	req, _ = mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"x","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":1}}}`))
	if _, err := req.Meta(); err == nil {
		t.Fatal("expected protocolVersion type error")
	}
}

func TestResponseEdges(t *testing.T) {
	if _, ok, err := (*mcp.Response)(nil).Result(); ok || err != nil {
		t.Fatal("nil result")
	}
	r := &mcp.Response{Stream: io.NopCloser(strings.NewReader("x"))}
	if _, ok, _ := r.Result(); ok {
		t.Fatal("stream result")
	}
	if err := r.SetResultField("k", 1); err == nil {
		t.Fatal("set on stream")
	}
	r = &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1}`)}
	if _, ok, err := r.Result(); ok || err != nil {
		t.Fatal("no result")
	}
	if err := r.SetResultField("k", "v"); err != nil {
		t.Fatal(err)
	}
	b, err := r.Bytes()
	if err != nil || !strings.Contains(string(b), `"k":"v"`) {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := (*mcp.Response)(nil).Bytes(); err == nil {
		t.Fatal("nil bytes")
	}
}

func TestWriteResponseNilAndDefaultStatus(t *testing.T) {
	rr := httptest.NewRecorder()
	if err := mcp.WriteResponse(rr, nil); err == nil {
		t.Fatal("expected error")
	}
	rr = httptest.NewRecorder()
	resp := &mcp.Response{Raw: []byte(`{}`), Header: map[string][]string{"X-A": {"b"}}}
	if err := mcp.WriteResponse(rr, resp); err != nil {
		t.Fatal(err)
	}
	if rr.Code != 200 || rr.Header().Get("X-A") != "b" {
		t.Fatalf("%d %v", rr.Code, rr.Header())
	}
	rr = httptest.NewRecorder()
	mcp.WriteError(rr, json.RawMessage("1"), "", nil)
	if rr.Code != 500 {
		t.Fatal(rr.Code)
	}
}

func TestNameParamNotRequired(t *testing.T) {
	for _, m := range []string{"skills/get", "events/poll", "tools/list", "server/discover"} {
		if _, req := mcp.NameParam(m); req {
			t.Fatalf("%s must not require Mcp-Name", m)
		}
	}
}

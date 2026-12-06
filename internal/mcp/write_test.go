package mcp_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

func TestWriteErrorNullID(t *testing.T) {
	rr := httptest.NewRecorder()
	mcp.WriteError(rr, nil, "rid", gwerr.ParseError(nil))
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if string(mustRaw(env["id"])) != "null" && env["id"] != nil {
		// encoding/json unmarshals JSON null as nil
		if env["id"] != nil {
			t.Fatalf("id %v", env["id"])
		}
	}
	if rr.Header().Get("Content-Type") != "application/json" {
		t.Fatal(rr.Header().Get("Content-Type"))
	}
}

func mustRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func TestWriteResponseBufferedAndStream(t *testing.T) {
	rr := httptest.NewRecorder()
	resp := &mcp.Response{HTTPStatus: 200, ContentType: "application/json", Raw: []byte(`{"jsonrpc":"2.0"}`)}
	if err := mcp.WriteResponse(rr, resp); err != nil {
		t.Fatal(err)
	}
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "jsonrpc") {
		t.Fatal(rr.Body.String())
	}

	rr = httptest.NewRecorder()
	resp = &mcp.Response{HTTPStatus: 200, Stream: io.NopCloser(bytes.NewReader([]byte("sse")))}
	if err := mcp.WriteResponse(rr, resp); err != nil {
		t.Fatal(err)
	}
	if rr.Body.String() != "sse" {
		t.Fatal(rr.Body.String())
	}
}

func TestResponseResultSetField(t *testing.T) {
	resp := &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"cursor":"a"}}`)}
	res, ok, err := resp.Result()
	if err != nil || !ok || string(res["cursor"]) != `"a"` {
		t.Fatalf("%v %v %v", res, ok, err)
	}
	if err := resp.SetResultField("cursor", "b"); err != nil {
		t.Fatal(err)
	}
	b, err := resp.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"cursor":"b"`) {
		t.Fatal(string(b))
	}
}

func TestParseRequestNotification(t *testing.T) {
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","method":"n","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !req.IsNotification() {
		t.Fatal("expected notification")
	}
}

func TestWriteErrorWWWAuthenticate(t *testing.T) {
	rr := httptest.NewRecorder()
	mcp.WriteError(rr, json.RawMessage("1"), "x", &gwerr.Error{
		HTTPStatus: http.StatusUnauthorized, RPCCode: gwerr.RPCUnauthorized,
		Reason: "invalid_token", Message: "no", Hint: "retry", WWWAuthenticate: `Bearer error="invalid_token"`,
	})
	if !strings.Contains(rr.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Fatal(rr.Header())
	}
}

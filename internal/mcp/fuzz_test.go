package mcp_test

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

func FuzzParseRequest(f *testing.F) {
	f.Add([]byte(`{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{}}`))
	f.Add([]byte(`[{"jsonrpc":"2.0"}]`))
	f.Add([]byte(``))
	f.Add([]byte(`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"echo"}}`))
	f.Add([]byte(`not json`))
	f.Fuzz(func(t *testing.T, b []byte) {
		req, err := mcp.ParseRequest(b)
		if err != nil {
			return
		}
		if req == nil {
			t.Fatal("nil request without error")
		}
		_, _ = req.Bytes()
		_, _ = req.Meta()
		_, _ = req.StringParam("name")
	})
}

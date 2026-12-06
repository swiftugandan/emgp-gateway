package protocol_test

import (
	"context"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/protocol"
)

func FuzzTransportHeaders(f *testing.F) {
	f.Add("2026-07-28", "tools/call", "echo", true, true, true, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`))
	f.Add("2026-07-28", "tools/list", "", true, true, false, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{}}`))
	f.Add("", "tools/call", "echo", false, true, true, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo"}}`))
	f.Add("2099-01-01", "tools/call", "echo", true, true, true, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo","_meta":{"io.modelcontextprotocol/protocolVersion":"2099-01-01"}}}`))
	f.Add("2026-07-28", "resources/read", "not-uri", true, true, true, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"resources/read","params":{"uri":"file://a"}}`))
	f.Add("2025-11-25", "tools/call", "echo", true, true, true, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`))
	f.Add("2026-07-28", "", "echo", true, false, true, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo"}}`))
	f.Add("2026-07-28", "skills/get", "", true, true, false, []byte(
		`{"jsonrpc":"2.0","id":"1","method":"skills/get","params":{"uri":"skill://x"}}`))

	stage := protocol.NewTransportStage(config.Protocol{SupportedVersions: []string{"2026-07-28"}})
	f.Fuzz(func(t *testing.T, protoH, methodH, nameH string, hasP, hasM, hasN bool, body []byte) {
		req, err := mcp.ParseRequest(body)
		if err != nil {
			return
		}
		ex := &pipeline.Exchange{
			Req: req,
			Transport: pipeline.TransportHeaders{
				ProtocolVersion:    protoH,
				Method:             methodH,
				Name:               nameH,
				HasProtocolVersion: hasP && protoH != "",
				HasMethod:          hasM && methodH != "",
				HasName:            hasN && nameH != "",
			},
		}
		err = stage.Handle(context.Background(), ex)
		if err == nil {
			return
		}
		ge, ok := gwerr.As(err)
		if !ok {
			t.Fatalf("non-gwerr error: %v", err)
		}
		switch ge.Reason {
		case gwerr.ReasonHeaderMissing, gwerr.ReasonHeaderMismatch, gwerr.ReasonUnsupportedProtocolVersion:
			if ge.Data["header"] == nil || ge.Data["expected"] == nil || ge.Data["received"] == nil {
				t.Fatalf("protocol error missing data fields: %+v", ge.Data)
			}
			if ge.HTTPStatus != 400 {
				t.Fatalf("http %d", ge.HTTPStatus)
			}
		case gwerr.ReasonInvalidRequest:
			return
		default:
			return
		}
	})
}

package protocol_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

func nameOK(method, param, value string) *pipeline.Exchange {
	params := metaParams(proto)
	if param != "" {
		params[param] = value
	}
	return &pipeline.Exchange{
		Req: rpc(method, params),
		Transport: pipeline.TransportHeaders{
			HasMethod:          true,
			Method:             method,
			HasProtocolVersion: true,
			ProtocolVersion:    proto,
			HasName:            true,
			Name:               value,
		},
	}
}

func TestMcpNameRequiredMethods(t *testing.T) {
	s := defaultStage()
	required := []struct {
		method string
		param  string
		value  string
	}{
		{"tools/call", "name", "echo"},
		{"prompts/get", "name", "greet"},
		{"resources/read", "uri", "file://fixture/doc.txt"},
		{"tasks/get", "taskId", "task-1"},
		{"tasks/update", "taskId", "task-2"},
		{"tasks/cancel", "taskId", "task-3"},
	}
	for _, tc := range required {
		t.Run(tc.method+"/ok", func(t *testing.T) {
			if err := s.Handle(context.Background(), nameOK(tc.method, tc.param, tc.value)); err != nil {
				t.Fatal(err)
			}
		})
		t.Run(tc.method+"/missing", func(t *testing.T) {
			ex := nameOK(tc.method, tc.param, tc.value)
			ex.Transport.HasName = false
			ex.Transport.Name = ""
			ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMissing)
			if ge.Data["header"] != gwerr.HeaderName || ge.Data["expected"] != tc.value {
				t.Fatalf("%+v", ge.Data)
			}
		})
		t.Run(tc.method+"/mismatch", func(t *testing.T) {
			ex := nameOK(tc.method, tc.param, tc.value)
			ex.Transport.Name = "not-" + tc.value
			ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMismatch)
			if ge.Data["expected"] != tc.value || ge.Data["received"] != "not-"+tc.value {
				t.Fatalf("%+v", ge.Data)
			}
			if ge.HTTPStatus != http.StatusBadRequest {
				t.Fatalf("http %d", ge.HTTPStatus)
			}
		})
	}
}

func TestMcpNameNotRequired(t *testing.T) {
	s := defaultStage()
	for _, method := range []string{
		"skills/get",
		"events/poll",
		"tools/list",
		"prompts/list",
		"resources/list",
		"skills/list",
		"events/list",
		"server/discover",
		"tasks/list",
	} {
		t.Run(method, func(t *testing.T) {
			ex := &pipeline.Exchange{
				Req: rpc(method, metaParams(proto)),
				Transport: pipeline.TransportHeaders{
					HasMethod:          true,
					Method:             method,
					HasProtocolVersion: true,
					ProtocolVersion:    proto,
				},
			}
			if err := s.Handle(context.Background(), ex); err != nil {
				t.Fatalf("%s must not require Mcp-Name: %v", method, err)
			}
			ex.Transport.HasName = true
			ex.Transport.Name = "ignored"
			if err := s.Handle(context.Background(), ex); err != nil {
				t.Fatalf("%s must ignore extra Mcp-Name: %v", method, err)
			}
		})
	}
}

func TestMcpNameMismatchAuditsDeny(t *testing.T) {
	sink := &recordingSink{}
	fwd := &countingFwd{}
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages:    []pipeline.Stage{defaultStage()},
		Forwarder: fwd,
		Audit:     sink,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":"core-17","method":"tools/call","params":{"name":"echo","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`
	rr := postJSON(t, chain, body, map[string]string{
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "not-echo",
		"MCP-Protocol-Version": proto,
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status %d %s", rr.Code, rr.Body.String())
	}
	if fwd.n != 0 {
		t.Fatal("upstream called")
	}
	if len(sink.events) != 1 || sink.events[0].Outcome != audit.OutcomeDeny || sink.events[0].UpstreamCalled {
		t.Fatalf("%+v", sink.events)
	}
	if sink.events[0].Reason != string(gwerr.ReasonHeaderMismatch) {
		t.Fatalf("reason %s", sink.events[0].Reason)
	}
}

func TestResourcesReadNameMismatchNoUpstream(t *testing.T) {
	sink := &recordingSink{}
	fwd := &countingFwd{}
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages:    []pipeline.Stage{defaultStage()},
		Forwarder: fwd,
		Audit:     sink,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":"core-18","method":"resources/read","params":{"uri":"file://fixture/doc.txt","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`
	rr := postJSON(t, chain, body, map[string]string{
		"Mcp-Method":           "resources/read",
		"Mcp-Name":             "file://other",
		"MCP-Protocol-Version": proto,
	})
	if rr.Code != 400 {
		t.Fatalf("status %d %s", rr.Code, rr.Body.String())
	}
	if fwd.n != 0 {
		t.Fatal("resources/read mismatch reached forwarder")
	}
	if sink.events[0].Reason != string(gwerr.ReasonHeaderMismatch) {
		t.Fatalf("%+v", sink.events)
	}
}

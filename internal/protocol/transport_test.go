package protocol_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/protocol"
)

const proto = "2026-07-28"

func defaultStage() pipeline.Stage {
	return protocol.NewTransportStage(config.Protocol{
		SupportedVersions: []string{proto},
	})
}

func rpc(method string, params map[string]any) *mcp.Request {
	if params == nil {
		params = map[string]any{}
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "1",
		"method":  method,
		"params":  params,
	})
	if err != nil {
		panic(err)
	}
	req, err := mcp.ParseRequest(body)
	if err != nil {
		panic(err)
	}
	return req
}

func metaParams(version string) map[string]any {
	return map[string]any{
		"_meta": map[string]any{
			"io.modelcontextprotocol/protocolVersion": version,
		},
	}
}

func mustReject(t *testing.T, err error, code int, reason gwerr.Reason) *gwerr.Error {
	t.Helper()
	ge, ok := gwerr.As(err)
	if !ok {
		t.Fatalf("err %v is not *gwerr.Error", err)
	}
	if ge.RPCCode != code {
		t.Fatalf("code %d, want %d (%s)", ge.RPCCode, code, ge.Reason)
	}
	if ge.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("http %d", ge.HTTPStatus)
	}
	if ge.Reason != reason {
		t.Fatalf("reason %s, want %s", ge.Reason, reason)
	}
	if ge.Data["header"] == nil || ge.Data["expected"] == nil || ge.Data["received"] == nil {
		t.Fatalf("missing header/expected/received in %+v", ge.Data)
	}
	return ge
}

func TestTransportStageIdentity(t *testing.T) {
	s := defaultStage()
	if s.Name() != "protocol.transport" || s.Phase() != pipeline.PhaseTransport {
		t.Fatalf("%s %d", s.Name(), s.Phase())
	}
	if err := s.Handle(context.Background(), nil); err == nil {
		t.Fatal("nil exchange must fail")
	}
	if err := s.Handle(context.Background(), &pipeline.Exchange{}); err == nil {
		t.Fatal("nil request must fail")
	}
}

func TestMethodHeader(t *testing.T) {
	s := defaultStage()
	t.Run("missing", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", metaParams(proto)),
			Transport: pipeline.TransportHeaders{
				HasProtocolVersion: true,
				ProtocolVersion:    proto,
			},
		}
		ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMissing)
		if ge.Data["header"] != gwerr.HeaderMethod {
			t.Fatalf("header %v", ge.Data["header"])
		}
		if ge.Data["expected"] != "tools/list" {
			t.Fatalf("expected %v", ge.Data["expected"])
		}
		if ge.Data["received"] != "" {
			t.Fatalf("received %v", ge.Data["received"])
		}
	})
	t.Run("mismatch", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/call", metaParams(proto)),
			Transport: pipeline.TransportHeaders{
				HasMethod:          true,
				Method:             "resources/read",
				HasProtocolVersion: true,
				ProtocolVersion:    proto,
			},
		}
		ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMismatch)
		if ge.Data["expected"] != "tools/call" || ge.Data["received"] != "resources/read" {
			t.Fatalf("%+v", ge.Data)
		}
	})
	t.Run("match", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", metaParams(proto)),
			Transport: pipeline.TransportHeaders{
				HasMethod:          true,
				Method:             "tools/list",
				HasProtocolVersion: true,
				ProtocolVersion:    proto,
			},
		}
		if err := s.Handle(context.Background(), ex); err != nil {
			t.Fatal(err)
		}
	})
}

func TestProtocolHeader(t *testing.T) {
	s := defaultStage()
	t.Run("missing", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", metaParams(proto)),
			Transport: pipeline.TransportHeaders{
				HasMethod: true,
				Method:    "tools/list",
			},
		}
		ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMissing)
		if ge.RPCCode != -32020 {
			t.Fatalf("missing protocol must be -32020, got %d", ge.RPCCode)
		}
		if ge.Data["header"] != gwerr.HeaderProtocolVersion {
			t.Fatalf("header %v", ge.Data["header"])
		}
	})
	t.Run("mismatch", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", metaParams(proto)),
			Transport: pipeline.TransportHeaders{
				HasMethod:          true,
				Method:             "tools/list",
				HasProtocolVersion: true,
				ProtocolVersion:    "2025-11-25",
			},
		}
		ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMismatch)
		if ge.RPCCode != -32020 {
			t.Fatalf("mismatch must be -32020, got %d", ge.RPCCode)
		}
		if ge.Data["expected"] != proto || ge.Data["received"] != "2025-11-25" {
			t.Fatalf("%+v", ge.Data)
		}
	})
	t.Run("unsupported after match", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/call", metaParams("2099-01-01")),
			Transport: pipeline.TransportHeaders{
				HasMethod:          true,
				Method:             "tools/call",
				HasProtocolVersion: true,
				ProtocolVersion:    "2099-01-01",
			},
		}
		ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCUnsupportedProtocolVersion, gwerr.ReasonUnsupportedProtocolVersion)
		if ge.Data["requested"] != "2099-01-01" {
			t.Fatalf("requested %v", ge.Data["requested"])
		}
		supported, ok := ge.Data["supported"].([]string)
		if !ok || len(supported) == 0 {
			t.Fatalf("supported %v", ge.Data["supported"])
		}
	})
	t.Run("legacy allows missing", func(t *testing.T) {
		s := protocol.NewTransportStage(config.Protocol{
			SupportedVersions:  []string{proto},
			AllowLegacyClients: true,
		})
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", metaParams(proto)),
			Transport: pipeline.TransportHeaders{
				HasMethod: true,
				Method:    "tools/list",
			},
		}
		if err := s.Handle(context.Background(), ex); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("legacy still rejects unsupported header", func(t *testing.T) {
		s := protocol.NewTransportStage(config.Protocol{
			SupportedVersions:  []string{proto},
			AllowLegacyClients: true,
		})
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", metaParams("2099-01-01")),
			Transport: pipeline.TransportHeaders{
				HasMethod:          true,
				Method:             "tools/list",
				HasProtocolVersion: true,
				ProtocolVersion:    "2099-01-01",
			},
		}
		ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCUnsupportedProtocolVersion, gwerr.ReasonUnsupportedProtocolVersion)
		if ge.Data["requested"] != "2099-01-01" {
			t.Fatalf("requested %v", ge.Data["requested"])
		}
	})
	t.Run("empty meta does not mismatch a present header", func(t *testing.T) {
		ex := &pipeline.Exchange{
			Req: rpc("tools/list", nil),
			Transport: pipeline.TransportHeaders{
				HasMethod:          true,
				Method:             "tools/list",
				HasProtocolVersion: true,
				ProtocolVersion:    proto,
			},
		}
		if err := s.Handle(context.Background(), ex); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCheckOrderMissingBeatsUnsupported(t *testing.T) {
	s := defaultStage()
	ex := &pipeline.Exchange{
		Req: rpc("tools/call", metaParams("2099-01-01")),
		Transport: pipeline.TransportHeaders{
			HasMethod: true,
			Method:    "tools/call",
		},
	}
	ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMissing)
	if ge.RPCCode != -32020 {
		t.Fatalf("CORE-14 collision: missing protocol must be -32020, got %d (%s)", ge.RPCCode, ge.Reason)
	}
}

func TestCheckOrderMismatchBeatsUnsupported(t *testing.T) {
	s := defaultStage()
	ex := &pipeline.Exchange{
		Req: rpc("tools/list", metaParams(proto)),
		Transport: pipeline.TransportHeaders{
			HasMethod:          true,
			Method:             "tools/list",
			HasProtocolVersion: true,
			ProtocolVersion:    "2099-01-01",
		},
	}
	ge := mustReject(t, s.Handle(context.Background(), ex), gwerr.RPCHeaderMismatch, gwerr.ReasonHeaderMismatch)
	if ge.RPCCode != -32020 {
		t.Fatalf("mismatch must be -32020, got %d", ge.RPCCode)
	}
}

func TestMalformedMeta(t *testing.T) {
	s := defaultStage()
	raw := []byte(`{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{"_meta":[]}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	ex := &pipeline.Exchange{
		Req: req,
		Transport: pipeline.TransportHeaders{
			HasMethod:          true,
			Method:             "tools/list",
			HasProtocolVersion: true,
			ProtocolVersion:    proto,
		},
	}
	err = s.Handle(context.Background(), ex)
	ge, ok := gwerr.As(err)
	if !ok || ge.Reason != gwerr.ReasonInvalidRequest {
		t.Fatalf("got %v", err)
	}
}

type recordingSink struct {
	events []audit.Event
}

func (s *recordingSink) Write(_ context.Context, e audit.Event) error {
	s.events = append(s.events, e)
	return nil
}
func (s *recordingSink) Close() error { return nil }

type countingFwd struct{ n int }

func (f *countingFwd) Forward(context.Context, *pipeline.Exchange, bool) (*mcp.Response, error) {
	f.n++
	return &mcp.Response{
		HTTPStatus:  http.StatusOK,
		ContentType: "application/json",
		Raw:         []byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`),
	}, nil
}

func postJSON(t *testing.T, chain http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	chain.ServeHTTP(rr, req)
	return rr
}

func TestRejectionAuditsDenyWithoutUpstream(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":"core-15","method":"tools/call","params":{"name":"echo","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`
	cases := []struct {
		name    string
		headers map[string]string
		reason  gwerr.Reason
		code    int
	}{
		{
			name: "missing method",
			headers: map[string]string{
				"MCP-Protocol-Version": proto,
			},
			reason: gwerr.ReasonHeaderMissing,
			code:   gwerr.RPCHeaderMismatch,
		},
		{
			name: "method mismatch",
			headers: map[string]string{
				"Mcp-Method":           "resources/read",
				"MCP-Protocol-Version": proto,
			},
			reason: gwerr.ReasonHeaderMismatch,
			code:   gwerr.RPCHeaderMismatch,
		},
		{
			name: "missing protocol",
			headers: map[string]string{
				"Mcp-Method": "tools/call",
			},
			reason: gwerr.ReasonHeaderMissing,
			code:   gwerr.RPCHeaderMismatch,
		},
		{
			name: "unsupported protocol",
			headers: map[string]string{
				"Mcp-Method":           "tools/call",
				"MCP-Protocol-Version": "2099-01-01",
			},
			reason: gwerr.ReasonUnsupportedProtocolVersion,
			code:   gwerr.RPCUnsupportedProtocolVersion,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
			reqBody := body
			if tc.reason == gwerr.ReasonUnsupportedProtocolVersion {
				reqBody = `{"jsonrpc":"2.0","id":"core-01","method":"tools/call","params":{"name":"echo","_meta":{"io.modelcontextprotocol/protocolVersion":"2099-01-01"}}}`
			}
			rr := postJSON(t, chain, reqBody, tc.headers)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("status %d %s", rr.Code, rr.Body.String())
			}
			if fwd.n != 0 {
				t.Fatal("upstream called")
			}
			if len(sink.events) != 1 {
				t.Fatalf("audit events %d", len(sink.events))
			}
			ev := sink.events[0]
			if ev.Outcome != audit.OutcomeDeny {
				t.Fatalf("outcome %s", ev.Outcome)
			}
			if ev.Reason != string(tc.reason) {
				t.Fatalf("reason %s, want %s", ev.Reason, tc.reason)
			}
			if ev.UpstreamCalled {
				t.Fatal("upstream_called")
			}
			if ev.RPCCode != tc.code {
				t.Fatalf("rpc %d", ev.RPCCode)
			}
		})
	}
}

func TestHappyPathForwards(t *testing.T) {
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
	body := `{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`
	rr := postJSON(t, chain, body, map[string]string{
		"Mcp-Method":           "tools/list",
		"MCP-Protocol-Version": proto,
	})
	if rr.Code != 200 {
		t.Fatalf("status %d %s", rr.Code, rr.Body.String())
	}
	if fwd.n != 1 {
		t.Fatalf("forwarder %d", fwd.n)
	}
	if len(sink.events) != 1 || sink.events[0].Outcome != audit.OutcomeAllow {
		t.Fatalf("%+v", sink.events)
	}
}

func TestDiscoverStubDoesNotBuffer(t *testing.T) {
	h := protocol.NewDiscoverFilter(&config.Route{ID: "r"})
	if h.Name() != "protocol.discover" {
		t.Fatal(h.Name())
	}
	if h.Applies(&pipeline.Exchange{Req: rpc("server/discover", nil)}) {
		t.Fatal("discover stub must not force buffer")
	}
}

func TestClippedHeaderValues(t *testing.T) {
	long := strings.Repeat("x", 300)
	e := gwerr.HeaderMismatch(gwerr.HeaderMethod, long, long)
	if len(e.Data["expected"].(string)) != 256 || len(e.Data["received"].(string)) != 256 {
		t.Fatalf("%+v", e.Data)
	}
}

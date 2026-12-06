package pipeline_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

type fakeForwarder struct {
	called atomic.Int32
	resp   *mcp.Response
	err    error
}

func (f *fakeForwarder) Forward(context.Context, *pipeline.Exchange, bool) (*mcp.Response, error) {
	f.called.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	if f.resp != nil {
		return f.resp, nil
	}
	return &mcp.Response{
		HTTPStatus:  http.StatusOK,
		ContentType: "application/json",
		Raw:         []byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`),
	}, nil
}

type recordingSink struct {
	events []audit.Event
}

func (s *recordingSink) Write(_ context.Context, e audit.Event) error {
	s.events = append(s.events, e)
	return nil
}
func (s *recordingSink) Close() error { return nil }

type orderStage struct {
	name  string
	phase pipeline.Phase
	order *[]string
	err   error
}

func (s orderStage) Name() string          { return s.name }
func (s orderStage) Phase() pipeline.Phase { return s.phase }
func (s orderStage) Handle(context.Context, *pipeline.Exchange) error {
	*s.order = append(*s.order, s.name)
	return s.err
}

func rpcBody(id, method string) io.Reader {
	return strings.NewReader(`{"jsonrpc":"2.0","id":"` + id + `","method":"` + method + `","params":{}}`)
}

func newChain(t *testing.T, opts pipeline.ChainOptions) *pipeline.Chain {
	t.Helper()
	if opts.Forwarder == nil {
		opts.Forwarder = &fakeForwarder{}
	}
	if opts.Metrics == nil {
		m, tr := telemetry.Noop()
		opts.Metrics, opts.Tracer = m, tr
	}
	c, err := pipeline.NewChain(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestChainStageOrder(t *testing.T) {
	var order []string
	fwd := &fakeForwarder{}
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			orderStage{name: "ext", phase: pipeline.PhaseExtensions, order: &order},
			orderStage{name: "authn", phase: pipeline.PhaseAuthenticate, order: &order},
			orderStage{name: "authz", phase: pipeline.PhaseAuthorize, order: &order},
			orderStage{name: "transport", phase: pipeline.PhaseTransport, order: &order},
		},
		Forwarder: fwd,
		Audit:     sink,
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list"))
	c.ServeHTTP(rr, req)
	want := []string{"authn", "transport", "authz", "ext"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", order, want)
	}
	if fwd.called.Load() != 1 {
		t.Fatalf("forwarder called %d, want 1", fwd.called.Load())
	}
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	if len(sink.events) != 1 || sink.events[0].Outcome != audit.OutcomeAllow {
		t.Fatalf("audit = %+v", sink.events)
	}
	if sink.events[0].RPCID != "1" {
		t.Fatalf("rpc_id = %q", sink.events[0].RPCID)
	}
}

func TestChainRejectShortCircuitsForwarder(t *testing.T) {
	var order []string
	fwd := &fakeForwarder{}
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			orderStage{name: "authn", phase: pipeline.PhaseAuthenticate, order: &order},
			orderStage{
				name:  "transport",
				phase: pipeline.PhaseTransport,
				order: &order,
				err: &gwerr.Error{
					HTTPStatus: http.StatusBadRequest,
					RPCCode:    gwerr.RPCHeaderMismatch,
					Reason:     "header_mismatch",
					Message:    "mismatch",
					Hint:       "fix the header",
				},
			},
			orderStage{name: "authz", phase: pipeline.PhaseAuthorize, order: &order},
		},
		Forwarder: fwd,
		Audit:     sink,
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("core-05", "tools/call")))
	if fwd.called.Load() != 0 {
		t.Fatal("forwarder must not be called after a stage reject")
	}
	if got := strings.Join(order, ","); got != "authn,transport" {
		t.Fatalf("order = %s", got)
	}
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rr.Code)
	}
	if len(sink.events) != 1 || sink.events[0].Outcome != audit.OutcomeDeny {
		t.Fatalf("audit = %+v", sink.events)
	}
	if sink.events[0].Stage != "transport" {
		t.Fatalf("stage = %q", sink.events[0].Stage)
	}
}

func TestChainAuditOnForwarderError(t *testing.T) {
	fwd := &fakeForwarder{err: gwerr.UpstreamUnavailable(io.EOF)}
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{Forwarder: fwd, Audit: sink})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("x", "tools/list")))
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("status %d", rr.Code)
	}
	if len(sink.events) != 1 || sink.events[0].Outcome != audit.OutcomeError {
		t.Fatalf("audit = %+v", sink.events)
	}
}

func TestChainRequestTooLarge(t *testing.T) {
	fwd := &fakeForwarder{}
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{
		Forwarder:       fwd,
		Audit:           sink,
		MaxRequestBytes: func(*config.Route) int64 { return 64 },
	})
	body := `{"id":"core-06-too-large","jsonrpc":"2.0","method":"tools/call","params":{"value":"` + strings.Repeat("x", 128) + `"}}`
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body)))
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if fwd.called.Load() != 0 {
		t.Fatal("oversized request reached forwarder")
	}
	if len(sink.events) != 1 || sink.events[0].Reason != string(gwerr.ReasonRequestTooLarge) {
		t.Fatalf("audit = %+v", sink.events)
	}
	ev := sink.events[0]
	if ev.RPCID != "core-06-too-large" || ev.UpstreamCalled || ev.Outcome != audit.OutcomeDeny {
		t.Fatalf("audit = %+v", ev)
	}
}

func TestChainRequestTooLargeOmitsRPCIDWhenUnread(t *testing.T) {
	fwd := &fakeForwarder{}
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{
		Forwarder:       fwd,
		Audit:           sink,
		MaxRequestBytes: func(*config.Route) int64 { return 8 },
	})
	body := `{"jsonrpc":"2.0","id":"late","method":"tools/call","params":{"value":"` + strings.Repeat("x", 64) + `"}}`
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body)))
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", rr.Code)
	}
	if len(sink.events) != 1 || sink.events[0].RPCID != "" || sink.events[0].UpstreamCalled {
		t.Fatalf("audit = %+v", sink.events)
	}
}

func TestChainParseError(t *testing.T) {
	fwd := &fakeForwarder{}
	c := newChain(t, pipeline.ChainOptions{Forwarder: fwd})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{not-json")))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rr.Code)
	}
	if fwd.called.Load() != 0 {
		t.Fatal("invalid JSON reached forwarder")
	}
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	errObj := env["error"].(map[string]any)
	if errObj["code"].(float64) != float64(gwerr.RPCParseError) {
		t.Fatalf("code %v", errObj["code"])
	}
}

func TestWriteErrorShape(t *testing.T) {
	rr := httptest.NewRecorder()
	mcp.WriteError(rr, json.RawMessage(`"abc"`), "req-1", &gwerr.Error{
		HTTPStatus: http.StatusBadRequest,
		RPCCode:    gwerr.RPCHeaderMismatch,
		Reason:     "header_mismatch",
		Message:    "Mcp-Name header does not match params.name",
		Hint:       "Set Mcp-Name to the exact tool name in params.name.",
		Data:       map[string]any{"header": "Mcp-Name", "expected": "echo", "received": "not-echo"},
	})
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env["jsonrpc"] != "2.0" || env["id"] != "abc" {
		t.Fatalf("envelope %+v", env)
	}
	data := env["error"].(map[string]any)["data"].(map[string]any)
	for _, k := range []string{"reason", "hint", "docs", "retryable", "requestId", "header"} {
		if _, ok := data[k]; !ok {
			t.Fatalf("missing data.%s in %v", k, data)
		}
	}
	if data["requestId"] != "req-1" {
		t.Fatalf("requestId %v", data["requestId"])
	}
}

func TestExchangeScratch(t *testing.T) {
	type key struct{}
	ex := &pipeline.Exchange{}
	ex.Set(key{}, 7)
	v, ok := ex.Get(key{})
	if !ok || v.(int) != 7 {
		t.Fatalf("got %v %v", v, ok)
	}
}

func TestNopHookDoesNotForceBuffer(t *testing.T) {
	var buffered atomic.Bool
	fwd := pipeline.ForwarderFunc(func(_ context.Context, _ *pipeline.Exchange, buffer bool) (*mcp.Response, error) {
		buffered.Store(buffer)
		return &mcp.Response{HTTPStatus: 200, Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`)}, nil
	})
	c := newChain(t, pipeline.ChainOptions{
		Hooks:     []pipeline.ResponseHook{pipeline.NopHook{N: "discover"}},
		Forwarder: fwd,
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "server/discover")))
	if buffered.Load() {
		t.Fatal("nop hook must not force buffering")
	}
}

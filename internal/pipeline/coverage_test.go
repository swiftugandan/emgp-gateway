package pipeline_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/authz"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

type applyingHook struct{ err error }

func (applyingHook) Name() string                    { return "apply" }
func (applyingHook) Applies(*pipeline.Exchange) bool { return true }
func (h applyingHook) OnResponse(context.Context, *pipeline.Exchange, *mcp.Response) error {
	return h.err
}

func TestNewChainValidation(t *testing.T) {
	if _, err := pipeline.NewChain(pipeline.ChainOptions{}); err == nil {
		t.Fatal("forwarder required")
	}
	if _, err := pipeline.NewChain(pipeline.ChainOptions{
		Forwarder: &fakeForwarder{},
		Stages:    []pipeline.Stage{nil},
	}); err == nil {
		t.Fatal("nil stage")
	}
	if _, err := pipeline.NewChain(pipeline.ChainOptions{
		Forwarder: &fakeForwarder{},
		Stages:    []pipeline.Stage{pipeline.NopStage{N: "x", P: 999}},
	}); err == nil {
		t.Fatal("bad phase")
	}
}

func TestNopStageAndHookNames(t *testing.T) {
	s := pipeline.NopStage{N: "transport", P: pipeline.PhaseTransport}
	if s.Name() != "transport" || s.Phase() != pipeline.PhaseTransport || s.Handle(context.Background(), nil) != nil {
		t.Fatal("nop stage")
	}
	h := pipeline.NopHook{N: "x"}
	if h.Name() != "x" || h.Applies(nil) || h.OnResponse(context.Background(), nil, nil) != nil {
		t.Fatal("nop hook")
	}
}

func TestHookAppliesBuffersAndCanFail(t *testing.T) {
	var buffered bool
	fwd := pipeline.ForwarderFunc(func(_ context.Context, _ *pipeline.Exchange, buffer bool) (*mcp.Response, error) {
		buffered = buffer
		return &mcp.Response{HTTPStatus: 200, Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`)}, nil
	})
	c := newChain(t, pipeline.ChainOptions{Forwarder: fwd, Hooks: []pipeline.ResponseHook{applyingHook{}}})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "server/discover")))
	if !buffered || rr.Code != 200 {
		t.Fatalf("buffered=%v status=%d", buffered, rr.Code)
	}
	c = newChain(t, pipeline.ChainOptions{Forwarder: fwd, Hooks: []pipeline.ResponseHook{applyingHook{err: gwerr.Internal(errors.New("hook"))}}})
	rr = httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "server/discover")))
	if rr.Code != 500 {
		t.Fatal(rr.Code)
	}
}

func TestAuthenticateSetsPrincipalAndTrace(t *testing.T) {
	p := &identity.Principal{Issuer: "http://as", Subject: "user:emgp-alice", ClientID: "c", Type: identity.PrincipalUser, Scopes: []string{"mcp:read"}}
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			pipeline.AuthenticateStage{Auth: testutil.FakeAuthenticator{Principal: p}},
			pipeline.AuthorizeStage{Authz: authz.NewScopeAuthorizer(config.Config{})},
		},
		Forwarder: &fakeForwarder{},
		Audit:     sink,
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/call"))
	req.Header.Set("traceparent", "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01")
	ctx := pipeline.WithRoute(req.Context(), &config.Route{ID: "fixture"})
	c.ServeHTTP(rr, req.WithContext(ctx))
	if rr.Code != 200 {
		t.Fatal(rr.Body.String())
	}
	if len(sink.events) != 1 || sink.events[0].Subject != "user:emgp-alice" || sink.events[0].Route != "fixture" {
		t.Fatalf("%+v", sink.events)
	}
	if sink.events[0].TraceID != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("trace %q", sink.events[0].TraceID)
	}
}

func TestAuthenticateError(t *testing.T) {
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			pipeline.AuthenticateStage{Auth: testutil.FakeAuthenticator{Err: &gwerr.Error{
				HTTPStatus: http.StatusUnauthorized, RPCCode: gwerr.RPCUnauthorized, Reason: "invalid_token", Message: "no", Hint: "no",
			}}},
		},
		Forwarder: &fakeForwarder{},
		Audit:     sink,
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("authn-02-expired", "tools/list")))
	if rr.Code != http.StatusUnauthorized {
		t.Fatal(rr.Code)
	}
	if len(sink.events) != 1 {
		t.Fatalf("audit events %d", len(sink.events))
	}
	ev := sink.events[0]
	if ev.RPCID != "authn-02-expired" || ev.Reason != "invalid_token" || ev.UpstreamCalled || ev.Outcome != audit.OutcomeDeny {
		t.Fatalf("audit = %+v", ev)
	}
}

func TestAuthorizeFailsClosedWhenPolicyUnavailable(t *testing.T) {
	p := &identity.Principal{Subject: "user:emgp-alice", Type: identity.PrincipalUser, Scopes: []string{"mcp:read"}}
	rt := &config.Route{
		ID:       "fixture",
		Resource: "http://127.0.0.1:8080/mcp",
		Policy:   config.Policy{File: t.TempDir() + "/missing-policy.json", DefaultScopes: []string{"mcp:read"}},
	}
	fwd := &fakeForwarder{}
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			pipeline.AuthenticateStage{Auth: testutil.FakeAuthenticator{Principal: p}},
			pipeline.AuthorizeStage{Authz: authz.NewScopeAuthorizer(config.Config{})},
		},
		Forwarder: fwd,
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"authz-03","method":"tools/call","params":{"name":"echo"}}`))
	c.ServeHTTP(rr, req.WithContext(pipeline.WithRoute(req.Context(), rt)))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatal(rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "policy_unavailable") {
		t.Fatal(rr.Body.String())
	}
	if fwd.called.Load() != 0 {
		t.Fatal("policy unavailability must deny before upstream")
	}
}

type plainErrAuthorizer struct{}

func (plainErrAuthorizer) Authorize(context.Context, *identity.Principal, authz.Operation, *config.Route) error {
	return errors.New("pdp timeout")
}

func TestAuthorizeStageWrapsUnknownError(t *testing.T) {
	fwd := &fakeForwarder{}
	c := newChain(t, pipeline.ChainOptions{
		Stages:    []pipeline.Stage{pipeline.AuthorizeStage{Authz: plainErrAuthorizer{}}},
		Forwarder: fwd,
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list")))
	if rr.Code != http.StatusInternalServerError {
		t.Fatal(rr.Code, rr.Body.String())
	}
	if fwd.called.Load() != 0 {
		t.Fatal("unknown authorizer error must deny before upstream")
	}
}

func TestNumericRPCIDInAudit(t *testing.T) {
	sink := &recordingSink{}
	c := newChain(t, pipeline.ChainOptions{Forwarder: &fakeForwarder{}, Audit: sink})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list","params":{}}`)))
	if len(sink.events) != 1 || sink.events[0].RPCID != "7" {
		t.Fatalf("%+v", sink.events)
	}
}

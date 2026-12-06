package skills_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/ext/skills"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

func TestCheckResourceURIAcceptsSafe(t *testing.T) {
	safe := []string{
		"skill://operations/refunds/SKILL.md",
		"skill://operations/other/SKILL.md",
		"ui://emgp-fixture/dashboard",
		"https://example.com/resources/file.txt",
		"skill://ops/refunds/foo.bar",
	}
	for _, uri := range safe {
		if err := skills.CheckResourceURI(uri); err != nil {
			t.Fatalf("%q: %v", uri, err)
		}
	}
}

func TestCheckResourceURIRejectsTraversal(t *testing.T) {
	bad := []string{
		"skill://operations/refunds/../../../../etc/passwd",
		"skill://operations/refunds/../../../etc/passwd",
		"skill://operations/refunds/./secret",
		"skill://operations/refunds/%2e%2e/%2e%2e/etc/passwd",
		"skill://operations/refunds/%2E%2E/etc/passwd",
		"skill://operations/refunds/%2e./etc/passwd",
		"skill://operations/refunds/.%2e/etc/passwd",
		"skill://operations/refunds/%252e%252e/etc/passwd",
		"skill://operations/refunds/%2fetc/passwd",
		"skill://operations/refunds/%2Fetc/passwd",
		`skill://operations/refunds/\etc\passwd`,
		"skill://operations/refunds/%5cetc",
		"skill://operations/refunds/%5Cetc",
		"skill://x/\x00/passwd",
		"skill://x/\n/passwd",
		"skill://x/" + strings.Repeat("a", 2049),
		"skill://x/%00passwd",
		"skill://x/%7fpasswd",
	}
	for _, uri := range bad {
		err := skills.CheckResourceURI(uri)
		if err == nil {
			t.Fatalf("accepted %q", uri)
		}
		ge, ok := gwerr.As(err)
		if !ok || ge.Reason != gwerr.ReasonUnsafeResourceURI || ge.HTTPStatus != 400 || ge.RPCCode != gwerr.RPCInvalidParams {
			t.Fatalf("%q: %+v", uri, err)
		}
	}
}

func TestCheckResourceURIEdges(t *testing.T) {
	if err := skills.CheckResourceURI(string([]byte{0xff, 0xfe, 0xfd})); err == nil {
		t.Fatal("invalid utf-8")
	}
	if err := skills.CheckResourceURI("../etc/passwd"); err == nil {
		t.Fatal("relative traversal")
	}
	if err := skills.CheckResourceURI("skill://x/%zz"); err == nil {
		t.Fatal("bad percent")
	}
	deep := "skill://x/" + strings.Repeat("%25", 8) + "2e"
	if err := skills.CheckResourceURI(deep); err == nil {
		t.Fatal("over-encoded dot")
	}
	if err := skills.CheckResourceURI("skill://ops/refunds/SKILL.md?x=1#frag"); err != nil {
		t.Fatal(err)
	}
	if err := skills.CheckResourceURI("skill://x/?#"); err != nil {
		t.Fatal(err)
	}
	if err := skills.CheckResourceURI("skill://x/%2e"); err == nil {
		t.Fatal("encoded single dot")
	}
}

func TestURIGuardStage(t *testing.T) {
	g := skills.NewURIGuard()
	if g.Name() != "skills.uri_guard" || g.Phase() != pipeline.PhaseExtensions {
		t.Fatalf("name/phase %s %d", g.Name(), g.Phase())
	}
	if err := g.Handle(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{}); err != nil {
		t.Fatal(err)
	}
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{Req: req}); err != nil {
		t.Fatal(err)
	}
	trav, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"skill://operations/refunds/../../../../etc/passwd"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{Req: trav}); err == nil {
		t.Fatal("expected reject")
	}
	skillGet, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"skills/get","params":{"uri":"skill://x/../y"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{Req: skillGet}); err == nil {
		t.Fatal("expected reject")
	}
	okURI, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"skill://operations/refunds/SKILL.md"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{Req: okURI}); err != nil {
		t.Fatal(err)
	}
}

type countingForwarder struct {
	hits int
	raw  []byte
}

func (f *countingForwarder) Forward(_ context.Context, _ *pipeline.Exchange, _ bool) (*mcp.Response, error) {
	f.hits++
	body := f.raw
	if len(body) == 0 {
		body = []byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`)
	}
	return &mcp.Response{HTTPStatus: http.StatusOK, ContentType: "application/json", Raw: body}, nil
}

type recordingSink struct {
	events []audit.Event
}

func (s *recordingSink) Write(_ context.Context, e audit.Event) error {
	s.events = append(s.events, e)
	return nil
}
func (s *recordingSink) Close() error { return nil }

func TestURIGuardDeniesBeforeUpstreamAndAudits(t *testing.T) {
	fwd := &countingForwarder{}
	sink := &recordingSink{}
	metrics, tracer := telemetry.Noop()
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages:    []pipeline.Stage{skills.NewURIGuard()},
		Forwarder: fwd,
		Audit:     sink,
		Metrics:   metrics,
		Tracer:    tracer,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":"skill-02-traversal","method":"resources/read","params":{"uri":"skill://operations/refunds/../../../../etc/passwd"}}`
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	chain.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if fwd.hits != 0 {
		t.Fatalf("upstream called %d times", fwd.hits)
	}
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	rpcErr, _ := env["error"].(map[string]any)
	if rpcErr["code"] != float64(-32602) {
		t.Fatalf("rpc %v", rpcErr)
	}
	data, _ := rpcErr["data"].(map[string]any)
	if data["reason"] != "unsafe_resource_uri" {
		t.Fatalf("data %v", data)
	}
	if len(sink.events) != 1 || sink.events[0].Outcome != audit.OutcomeDeny || sink.events[0].Reason != "unsafe_resource_uri" {
		t.Fatalf("audit %+v", sink.events)
	}
	if sink.events[0].UpstreamCalled {
		t.Fatal("audit claimed upstream was called")
	}
}

func TestURIGuardAllowsSafeResourceRead(t *testing.T) {
	fwd := &countingForwarder{raw: []byte(`{"jsonrpc":"2.0","id":"1","result":{"contents":[{"uri":"skill://operations/refunds/SKILL.md"}]}}`)}
	metrics, tracer := telemetry.Noop()
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages:    []pipeline.Stage{skills.NewURIGuard()},
		Forwarder: fwd,
		Metrics:   metrics,
		Tracer:    tracer,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":"1","method":"resources/read","params":{"uri":"skill://operations/refunds/SKILL.md"}}`
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	chain.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || fwd.hits != 1 {
		t.Fatalf("status %d hits %d", rr.Code, fwd.hits)
	}
	if !strings.Contains(rr.Body.String(), "SKILL.md") {
		t.Fatalf("body %s", rr.Body.String())
	}
}

func TestURIGuardMissingURIIsNotRejected(t *testing.T) {
	g := skills.NewURIGuard()
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{Req: req}); err != nil {
		t.Fatal(err)
	}
}

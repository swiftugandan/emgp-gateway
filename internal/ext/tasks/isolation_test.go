package tasks_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/ext/tasks"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

type taskUpstream struct {
	hits   atomic.Int32
	lastID atomic.Value
	seq    atomic.Int32
}

func (u *taskUpstream) Forward(_ context.Context, ex *pipeline.Exchange, _ bool) (*mcp.Response, error) {
	u.hits.Add(1)
	if ex != nil && ex.Req != nil {
		if id, ok := ex.Req.StringParam("taskId"); ok {
			u.lastID.Store(id)
		}
		if ex.Req.Method == "tools/call" {
			n := u.seq.Add(1)
			id := fmt.Sprintf("task-fixture-%03d", n)
			body := `{"jsonrpc":"2.0","id":"1","result":{"resultType":"task","taskId":"` + id + `","ttlMs":60000,"status":"working"}}`
			return &mcp.Response{HTTPStatus: http.StatusOK, ContentType: "application/json", Raw: []byte(body)}, nil
		}
	}
	return &mcp.Response{
		HTTPStatus:  http.StatusOK,
		ContentType: "application/json",
		Raw:         []byte(`{"jsonrpc":"2.0","id":"1","result":{"resultType":"complete","status":"working"}}`),
	}, nil
}

type recordingSink struct {
	mu     sync.Mutex
	events []audit.Event
}

func (s *recordingSink) Write(_ context.Context, e audit.Event) error {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
	return nil
}
func (s *recordingSink) Close() error { return nil }

func alice() *identity.Principal {
	return &identity.Principal{Issuer: "https://as.example", Subject: "user:emgp-alice"}
}
func bob() *identity.Principal {
	return &identity.Principal{Issuer: "https://as.example", Subject: "user:emgp-bob"}
}

func testChain(t *testing.T, auth identity.Authenticator, store tasks.Store, fwd pipeline.Forwarder, sink audit.Sink) *pipeline.Chain {
	t.Helper()
	metrics, tracer := telemetry.Noop()
	c, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages: []pipeline.Stage{
			pipeline.AuthenticateStage{Auth: auth},
			tasks.NewGuard(store),
		},
		Hooks:     []pipeline.ResponseHook{tasks.NewRecorder(store, time.Hour)},
		Forwarder: fwd,
		Audit:     sink,
		Metrics:   metrics,
		Tracer:    tracer,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func post(chain http.Handler, body, bearer string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req = req.WithContext(pipeline.WithRoute(req.Context(), &config.Route{ID: "fixture"}))
	chain.ServeHTTP(rr, req)
	return rr
}

func TestGuardRecorderIsolationWithFakeAuthenticator(t *testing.T) {
	store := tasks.NewMemoryStore(32, time.Now)
	fwd := &taskUpstream{}
	sink := &recordingSink{}
	fa := &testutil.FakeAuthenticator{Principal: alice()}
	chain := testChain(t, fa, store, fwd, sink)

	create := taskCapableCall("async_task", `{"mode":"owner-private"}`)
	rr := post(chain, create, "alice")
	if rr.Code != http.StatusOK {
		t.Fatalf("create %d %s", rr.Code, rr.Body.String())
	}
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	result := env["result"].(map[string]any)
	taskID := result["taskId"].(string)
	if taskID == "" || result["resultType"] != "task" {
		t.Fatalf("result %v", result)
	}

	getBody := `{"jsonrpc":"2.0","id":"g","method":"tasks/get","params":{"taskId":"` + taskID + `"}}`
	rr = post(chain, getBody, "alice")
	if rr.Code != http.StatusOK {
		t.Fatalf("owner get %d %s", rr.Code, rr.Body.String())
	}
	if id, _ := fwd.lastID.Load().(string); id != taskID {
		t.Fatalf("rewrote task id: upstream saw %q", id)
	}
	ownerHits := fwd.hits.Load()

	fa.Principal = bob()
	rr = post(chain, getBody, "bob")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("bob get %d %s", rr.Code, rr.Body.String())
	}
	foreign := rr.Body.String()
	if fwd.hits.Load() != ownerHits {
		t.Fatal("foreign get reached upstream")
	}

	unknown := `{"jsonrpc":"2.0","id":"u","method":"tasks/get","params":{"taskId":"no-such-task"}}`
	rr = post(chain, unknown, "bob")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("unknown get %d %s", rr.Code, rr.Body.String())
	}
	if denialShape(foreign) != denialShape(rr.Body.String()) {
		t.Fatalf("existence oracle: foreign=%s unknown=%s", foreign, rr.Body.String())
	}
	if fwd.hits.Load() != ownerHits {
		t.Fatal("unknown get reached upstream")
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	denies := 0
	for _, e := range sink.events {
		if e.Outcome == audit.OutcomeDeny && e.Reason == "task_not_owned" {
			denies++
			if e.UpstreamCalled {
				t.Fatal("deny audited as upstream called")
			}
		}
	}
	if denies < 2 {
		t.Fatalf("expected audited denials, got %+v", sink.events)
	}
}

func TestGuardDoesNotApplyToOtherMethods(t *testing.T) {
	g := tasks.NewGuard(tasks.NewMemoryStore(1, time.Now))
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Handle(context.Background(), &pipeline.Exchange{Req: req}); err != nil {
		t.Fatal(err)
	}
	if g.Name() != "tasks.guard" || g.Phase() != pipeline.PhaseExtensions {
		t.Fatal(g.Name())
	}
	h := tasks.NewRecorder(nil, time.Hour)
	if h.Name() != "tasks.recorder" {
		t.Fatal(h.Name())
	}
	if h.Applies(&pipeline.Exchange{Req: req}) || h.Applies(nil) {
		t.Fatal("recorder must apply only to task-capable tools/call")
	}
	plain, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"stream_sse"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if h.Applies(&pipeline.Exchange{Req: plain}) {
		t.Fatal("recorder must not buffer tools/call that did not advertise Tasks")
	}
	call, err := mcp.ParseRequest([]byte(taskCapableCall("async_task", `{"mode":"owner-private"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if !h.Applies(&pipeline.Exchange{Req: call}) {
		t.Fatal("recorder should apply to task-capable tools/call")
	}
}

func TestRecorderTTLAndNonTask(t *testing.T) {
	store := tasks.NewMemoryStore(4, time.Now)
	h := tasks.NewRecorder(store, 5*time.Second)
	call, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"async_task"}}`))
	if err != nil {
		t.Fatal(err)
	}
	ex := &pipeline.Exchange{Req: call, Principal: alice(), Route: &config.Route{ID: "fixture"}}
	resp := &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"resultType":"task","taskId":"t-short","ttlMs":1000}}`)}
	if err := h.OnResponse(context.Background(), ex, resp); err != nil {
		t.Fatal(err)
	}
	o, err := store.Get(context.Background(), "fixture", "t-short")
	if err != nil {
		t.Fatal(err)
	}
	if o.ExpiresAt.Sub(o.CreatedAt) != time.Second {
		t.Fatalf("ttl %s", o.ExpiresAt.Sub(o.CreatedAt))
	}
	resp2 := &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"resultType":"complete"}}`)}
	if err := h.OnResponse(context.Background(), ex, resp2); err != nil {
		t.Fatal(err)
	}
	if err := h.OnResponse(context.Background(), ex, nil); err != nil {
		t.Fatal(err)
	}
	resp3 := &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"resultType":"task","taskId":"t-long","ttlMs":9999999}}`)}
	if err := h.OnResponse(context.Background(), ex, resp3); err != nil {
		t.Fatal(err)
	}
	o2, err := store.Get(context.Background(), "fixture", "t-long")
	if err != nil {
		t.Fatal(err)
	}
	if o2.ExpiresAt.Sub(o2.CreatedAt) != 5*time.Second {
		t.Fatalf("max ttl %s", o2.ExpiresAt.Sub(o2.CreatedAt))
	}
	resp4 := &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"resultType":"task"}}`)}
	if err := h.OnResponse(context.Background(), ex, resp4); err != nil {
		t.Fatal(err)
	}
}

func TestGuardUpdateAndCancel(t *testing.T) {
	store := tasks.NewMemoryStore(4, time.Now)
	ctx := context.Background()
	_ = store.Put(ctx, tasks.Ownership{RouteID: "fixture", TaskID: "t1", PrincipalKey: alice().Key(), ExpiresAt: time.Now().Add(time.Hour)})
	g := tasks.NewGuard(store)
	for _, method := range []string{"tasks/update", "tasks/cancel"} {
		req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"taskId":"t1"}}`))
		if err != nil {
			t.Fatal(err)
		}
		ex := &pipeline.Exchange{Req: req, Principal: alice(), Route: &config.Route{ID: "fixture"}}
		if err := g.Handle(ctx, ex); err != nil {
			t.Fatalf("%s owner: %v", method, err)
		}
		ex.Principal = bob()
		if err := g.Handle(ctx, ex); err == nil {
			t.Fatalf("%s foreign allowed", method)
		}
	}
}

func TestNilStoreDeniesTasks(t *testing.T) {
	g := tasks.NewGuard(nil)
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tasks/get","params":{"taskId":"x"}}`))
	if err != nil {
		t.Fatal(err)
	}
	err = g.Handle(context.Background(), &pipeline.Exchange{Req: req})
	ge, ok := gwerr.As(err)
	if !ok || ge.Reason != gwerr.ReasonTaskNotOwned {
		t.Fatalf("%v", err)
	}
}

type headerAuth struct {
	mu sync.Mutex
	by map[string]*identity.Principal
}

func (a *headerAuth) Authenticate(_ context.Context, r *http.Request, _ *config.Route) (*identity.Principal, error) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.by[tok], nil
}

func TestTwoPrincipalsRace(t *testing.T) {
	store := tasks.NewMemoryStore(64, time.Now)
	fwd := &taskUpstream{}
	auth := &headerAuth{by: map[string]*identity.Principal{"alice": alice(), "bob": bob()}}
	chain := testChain(t, auth, store, fwd, &recordingSink{})

	var wg sync.WaitGroup
	errCh := make(chan string, 8)
	run := func(token string) {
		defer wg.Done()
		create := taskCapableCall("async_task", `{}`)
		rr := post(chain, create, token)
		if rr.Code != http.StatusOK {
			errCh <- "create " + token + " " + rr.Body.String()
			return
		}
		var env map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			errCh <- err.Error()
			return
		}
		id := env["result"].(map[string]any)["taskId"].(string)
		get := `{"jsonrpc":"2.0","id":"g","method":"tasks/get","params":{"taskId":"` + id + `"}}`
		rr = post(chain, get, token)
		if rr.Code != http.StatusOK {
			errCh <- "own get " + token
			return
		}
		other := "bob"
		if token == "bob" {
			other = "alice"
		}
		rr = post(chain, get, other)
		if rr.Code != http.StatusForbidden {
			errCh <- "cross get allowed for " + other
		}
	}
	wg.Add(2)
	go run("alice")
	go run("bob")
	wg.Wait()
	close(errCh)
	for s := range errCh {
		t.Error(s)
	}
}

func taskCapableCall(name, args string) string {
	if args == "" {
		args = "{}"
	}
	return `{"jsonrpc":"2.0","id":"c","method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `,"_meta":{"io.modelcontextprotocol/clientCapabilities":{"extensions":{"io.modelcontextprotocol/tasks":{}}}}}}`
}

func denialShape(body string) string {
	var env map[string]any
	if json.Unmarshal([]byte(body), &env) != nil {
		return body
	}
	err, _ := env["error"].(map[string]any)
	data, _ := err["data"].(map[string]any)
	return fmt.Sprintf("%v|%v|%v|%v", err["code"], err["message"], data["reason"], data["hint"])
}

func TestGuardNilExchange(t *testing.T) {
	g := tasks.NewGuard(tasks.NewMemoryStore(1, time.Now))
	if err := g.Handle(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

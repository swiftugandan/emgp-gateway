package events_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/ext/events"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

func testKey(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 3)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

type pollUpstream struct {
	hits     int
	lastCur  string
	response []byte
}

func (u *pollUpstream) Forward(_ context.Context, ex *pipeline.Exchange, _ bool) (*mcp.Response, error) {
	u.hits++
	if ex != nil && ex.Req != nil {
		u.lastCur, _ = ex.Req.StringParam("cursor")
	}
	body := u.response
	if len(body) == 0 {
		body = []byte(`{"jsonrpc":"2.0","id":"1","result":{"resultType":"complete","events":[],"cursor":"cursor:v1:0","hasMore":false,"nextPollMs":0,"truncated":false}}`)
	}
	return &mcp.Response{HTTPStatus: http.StatusOK, ContentType: "application/json", Raw: body}, nil
}

type recordingSink struct{ events []audit.Event }

func (s *recordingSink) Write(_ context.Context, e audit.Event) error {
	s.events = append(s.events, e)
	return nil
}
func (s *recordingSink) Close() error { return nil }

func alice() *identity.Principal {
	return &identity.Principal{Issuer: "https://as.example", Subject: "user:emgp-alice"}
}
func bob() *identity.Principal {
	return &identity.Principal{Issuer: "https://as.example", Subject: "user:emgp-bob"}
}

func eventChain(t *testing.T, auth identity.Authenticator, sealer events.Sealer, fwd pipeline.Forwarder, sink audit.Sink) *pipeline.Chain {
	t.Helper()
	m, tr := telemetry.Noop()
	c, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages:    []pipeline.Stage{pipeline.AuthenticateStage{Auth: auth}, events.NewOpenStage(sealer)},
		Hooks:     []pipeline.ResponseHook{events.NewSealHook(sealer)},
		Forwarder: fwd,
		Audit:     sink,
		Metrics:   m,
		Tracer:    tr,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func postPoll(chain http.Handler, body string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req = req.WithContext(pipeline.WithRoute(req.Context(), &config.Route{ID: "fixture"}))
	chain.ServeHTTP(rr, req)
	return rr
}

func TestSealOpenPagingFlagsUntouched(t *testing.T) {
	ring, err := events.ParseKeyRing("k1:" + testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealer := events.NewHMACSealer(ring, time.Hour, time.Now)
	fwd := &pollUpstream{response: []byte(`{"jsonrpc":"2.0","id":"1","result":{"resultType":"complete","events":[{"eventId":"demo-activity-001"}],"cursor":"cursor:v1:1","hasMore":true,"nextPollMs":0,"truncated":false}}`)}
	fa := &testutil.FakeAuthenticator{Principal: alice()}
	chain := eventChain(t, fa, sealer, fwd, &recordingSink{})
	body := `{"jsonrpc":"2.0","id":"1","method":"events/poll","params":{"name":"demo.activity","cursor":null}}`
	rr := postPoll(chain, body)
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	res := env["result"].(map[string]any)
	if res["hasMore"] != true || res["nextPollMs"] != float64(0) || res["truncated"] != false {
		t.Fatalf("paging %v", res)
	}
	cur, _ := res["cursor"].(string)
	if cur == "" || cur == "cursor:v1:1" || !strings.HasPrefix(cur, "ec1.") {
		t.Fatalf("cursor not sealed: %q", cur)
	}
	if fwd.lastCur != "" {
		t.Fatalf("null cursor should not set a string param, got %q", fwd.lastCur)
	}

	page := `{"jsonrpc":"2.0","id":"2","method":"events/poll","params":{"name":"demo.activity","cursor":"` + cur + `"}}`
	rr = postPoll(chain, page)
	if rr.Code != http.StatusOK {
		t.Fatalf("page %d %s", rr.Code, rr.Body.String())
	}
	if fwd.lastCur != "cursor:v1:1" {
		t.Fatalf("upstream cursor %q", fwd.lastCur)
	}
}

func TestCrossPrincipalCursorDeniedAndAudited(t *testing.T) {
	ring, err := events.ParseKeyRing("k1:" + testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealer := events.NewHMACSealer(ring, time.Hour, time.Now)
	fwd := &pollUpstream{}
	sink := &recordingSink{}
	fa := &testutil.FakeAuthenticator{Principal: alice()}
	chain := eventChain(t, fa, sealer, fwd, sink)
	rr := postPoll(chain, `{"jsonrpc":"2.0","id":"1","method":"events/poll","params":{"name":"demo.activity","cursor":null}}`)
	var env map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	cur := env["result"].(map[string]any)["cursor"].(string)
	hits := fwd.hits

	fa.Principal = bob()
	rr = postPoll(chain, `{"jsonrpc":"2.0","id":"2","method":"events/poll","params":{"name":"demo.activity","cursor":"`+cur+`"}}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("bob %d %s", rr.Code, rr.Body.String())
	}
	if fwd.hits != hits {
		t.Fatal("foreign poll reached upstream")
	}
	if !strings.Contains(rr.Body.String(), "cursor_not_owned") {
		t.Fatalf("body %s", rr.Body.String())
	}
	denied := false
	for _, e := range sink.events {
		if e.Outcome == audit.OutcomeDeny && e.Reason == "cursor_not_owned" && !e.UpstreamCalled {
			denied = true
		}
	}
	if !denied {
		t.Fatalf("audit %+v", sink.events)
	}
}

func TestInvalidCursorForged(t *testing.T) {
	ring, err := events.ParseKeyRing("k1:" + testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealer := events.NewHMACSealer(ring, time.Hour, time.Now)
	fwd := &pollUpstream{}
	fa := &testutil.FakeAuthenticator{Principal: alice()}
	chain := eventChain(t, fa, sealer, fwd, &recordingSink{})
	hits := 0
	rr := postPoll(chain, `{"jsonrpc":"2.0","id":"1","method":"events/poll","params":{"name":"demo.activity","cursor":"cursor:v1:0"}}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	if fwd.hits != hits {
		t.Fatal("forged cursor reached upstream")
	}
	ge := gwerr.InvalidCursor()
	if ge.RPCCode != -32602 {
		t.Fatal(ge.RPCCode)
	}
}

func TestSealHookAppliesOnlyPoll(t *testing.T) {
	h := events.NewSealHook(nil)
	if h.Name() != "events.seal" || h.Applies(nil) {
		t.Fatal("applies")
	}
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if h.Applies(&pipeline.Exchange{Req: req}) {
		t.Fatal("must not apply to tools/list")
	}
	poll, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"demo.activity","cursor":null}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !h.Applies(&pipeline.Exchange{Req: poll}) {
		t.Fatal("must apply to events/poll")
	}
	st := events.NewOpenStage(nil)
	if st.Name() != "events.open" || st.Phase() != pipeline.PhaseExtensions {
		t.Fatal(st.Name())
	}
	if err := st.Handle(context.Background(), &pipeline.Exchange{Req: poll}); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownEventErrorPassthrough(t *testing.T) {
	ring, err := events.ParseKeyRing("k1:" + testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealer := events.NewHMACSealer(ring, time.Hour, time.Now)
	fwd := &pollUpstream{response: []byte(`{"jsonrpc":"2.0","id":"1","error":{"code":-32023,"message":"not found","data":{"kind":"event"}}}`)}
	fa := &testutil.FakeAuthenticator{Principal: alice()}
	chain := eventChain(t, fa, sealer, fwd, &recordingSink{})
	rr := postPoll(chain, `{"jsonrpc":"2.0","id":"1","method":"events/poll","params":{"name":"not-present","cursor":null}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `"kind":"event"`) {
		t.Fatalf("body %s", rr.Body.String())
	}
}

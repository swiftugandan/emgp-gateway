package tasks_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/ext/tasks"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

func TestRecorderDoesNotApplyToStreamSSE(t *testing.T) {
	h := tasks.NewRecorder(tasks.NewMemoryStore(1, time.Now), time.Hour)
	req, err := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":"core-07","method":"tools/call","params":{"name":"stream_sse","arguments":{"mode":"full"},"_meta":{"io.modelcontextprotocol/clientCapabilities":{}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if h.Applies(&pipeline.Exchange{Req: req}) {
		t.Fatal("stream_sse must stay on the streaming path")
	}
}

func TestRecorderWrapsStreamWithoutWithholding(t *testing.T) {
	store := tasks.NewMemoryStore(4, time.Now)
	h := tasks.NewRecorder(store, time.Hour)
	req, err := mcp.ParseRequest([]byte(taskCapableCall("async_task", `{}`)))
	if err != nil {
		t.Fatal(err)
	}
	ex := &pipeline.Exchange{Req: req, Principal: alice(), Route: &config.Route{ID: "fixture"}}

	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, ": heartbeat\n\n")
		time.Sleep(250 * time.Millisecond)
		_, _ = io.WriteString(pw, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"resultType\":\"task\",\"taskId\":\"t-stream\",\"ttlMs\":1000}}\n\n")
		_ = pw.Close()
	}()

	resp := &mcp.Response{HTTPStatus: 200, ContentType: "text/event-stream", Stream: pr}
	if err := h.OnResponse(context.Background(), ex, resp); err != nil {
		t.Fatal(err)
	}
	if resp.Stream == nil {
		t.Fatal("expected wrapped stream")
	}

	gotFirst := make([]byte, 64)
	n, err := resp.Stream.Read(gotFirst)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotFirst[:n]), "heartbeat") {
		t.Fatalf("first read %q", gotFirst[:n])
	}
	rest, err := io.ReadAll(resp.Stream)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Stream.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rest), "t-stream") {
		t.Fatalf("rest %q", rest)
	}
	o, err := store.Get(context.Background(), "fixture", "t-stream")
	if err != nil {
		t.Fatal(err)
	}
	if o.PrincipalKey != alice().Key() {
		t.Fatalf("owner %q", o.PrincipalKey)
	}
}

func TestToolsCallSSEStreamsAndCancels(t *testing.T) {
	var cancelled atomic.Bool
	var startOnce sync.Once
	started := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("upstream missing flusher")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ": heartbeat\n\n")
		flusher.Flush()
		_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":1}}\n\n")
		flusher.Flush()
		startOnce.Do(func() { close(started) })
		select {
		case <-r.Context().Done():
			cancelled.Store(true)
			return
		case <-time.After(2 * time.Second):
			_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"resultType\":\"complete\"}}\n\n")
			flusher.Flush()
		}
	}))
	t.Cleanup(up.Close)

	store := tasks.NewMemoryStore(8, time.Now)
	fwd, err := proxy.NewForwarder(&config.Route{ID: "fixture", Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	metrics, tracer := telemetry.Noop()
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Hooks:     []pipeline.ResponseHook{tasks.NewRecorder(store, time.Hour)},
		Forwarder: fwd,
		Metrics:   metrics,
		Tracer:    tracer,
	})
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(pipeline.WithRoute(r.Context(), &config.Route{ID: "fixture"}))
		chain.ServeHTTP(w, r)
	}))
	t.Cleanup(gw.Close)

	body := `{"jsonrpc":"2.0","id":"core-07-cancel","method":"tools/call","params":{"name":"stream_sse","arguments":{"mode":"cancel"}}}`
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gw.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	startedAt := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		t.Fatalf("content-type %s", resp.Header.Get("Content-Type"))
	}

	buf := make([]byte, 512)
	n, err := resp.Body.Read(buf)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	elapsed := time.Since(startedAt)
	chunk := string(buf[:n])
	if !strings.Contains(chunk, "heartbeat") && !strings.Contains(chunk, "notifications/progress") {
		t.Fatalf("first chunk %q", chunk)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("first SSE event withheld: %s", elapsed)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("upstream did not emit the first event")
	}
	_ = resp.Body.Close()
	cancel()

	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if cancelled.Load() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("client disconnect did not cancel upstream")
}

func TestTaskCapableSSEStillStreamsAndRecords(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ": heartbeat\n\n")
		flusher.Flush()
		time.Sleep(250 * time.Millisecond)
		_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":\"c\",\"result\":{\"resultType\":\"task\",\"taskId\":\"t-sse\",\"ttlMs\":5000}}\n\n")
		flusher.Flush()
	}))
	t.Cleanup(up.Close)

	store := tasks.NewMemoryStore(8, time.Now)
	fwd, err := proxy.NewForwarder(&config.Route{ID: "fixture", Upstream: config.Upstream{URL: up.URL}}, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	metrics, tracer := telemetry.Noop()
	fa := &testutil.FakeAuthenticator{Principal: alice()}
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Stages:    []pipeline.Stage{pipeline.AuthenticateStage{Auth: fa}},
		Hooks:     []pipeline.ResponseHook{tasks.NewRecorder(store, time.Hour)},
		Forwarder: fwd,
		Metrics:   metrics,
		Tracer:    tracer,
	})
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(pipeline.WithRoute(r.Context(), &config.Route{ID: "fixture"}))
		chain.ServeHTTP(w, r)
	}))
	t.Cleanup(gw.Close)

	started := time.Now()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, gw.URL+"/mcp", strings.NewReader(taskCapableCall("async_task", `{}`)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 64)
	n, err := resp.Body.Read(buf)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if time.Since(started) > 400*time.Millisecond {
		t.Fatalf("task-capable SSE was buffered: %s", time.Since(started))
	}
	if !strings.Contains(string(buf[:n]), "heartbeat") {
		t.Fatalf("first chunk %q", buf[:n])
	}
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rest), "t-sse") {
		t.Fatalf("rest %q", rest)
	}
	o, err := store.Get(context.Background(), "fixture", "t-sse")
	if err != nil {
		t.Fatal(err)
	}
	if o.PrincipalKey != alice().Key() {
		t.Fatalf("owner %q", o.PrincipalKey)
	}
}

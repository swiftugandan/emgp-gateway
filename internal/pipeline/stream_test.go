package pipeline_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/ext/tasks"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

func TestTaskRecorderDoesNotBufferPlainToolsCall(t *testing.T) {
	store := tasks.NewMemoryStore(4, time.Now)
	rec := tasks.NewRecorder(store, time.Hour)
	var buffered bool
	fwd := pipeline.ForwarderFunc(func(_ context.Context, _ *pipeline.Exchange, buffer bool) (*mcp.Response, error) {
		buffered = buffer
		return &mcp.Response{HTTPStatus: http.StatusOK, Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`)}, nil
	})
	c := newChain(t, pipeline.ChainOptions{Forwarder: fwd, Hooks: []pipeline.ResponseHook{rec}})

	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"stream_sse"}}`)))
	if buffered {
		t.Fatal("tools/call without Tasks capability must stream")
	}
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Body.String())
	}

	rr = httptest.NewRecorder()
	body := `{"jsonrpc":"2.0","id":"c","method":"tools/call","params":{"name":"async_task","arguments":{},"_meta":{"io.modelcontextprotocol/clientCapabilities":{"extensions":{"io.modelcontextprotocol/tasks":{}}}}}}`
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body)))
	if !buffered {
		t.Fatal("task-capable tools/call should buffer JSON CreateTaskResult")
	}
}

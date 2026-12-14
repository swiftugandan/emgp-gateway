package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

const (
	tasksExtension = "io.modelcontextprotocol/tasks"
	// scanCap bounds the recorder's look-aside copy of a streamed body.
	// Task CreateTaskResult objects are small JSON; this is not a second buffer
	// of the client-facing stream.
	scanCap = 256 << 10
)

type recorder struct {
	store  Store
	maxTTL time.Duration
}

// NewRecorder records (routeID, taskId) → principal on a tools/call that
// returns resultType=task. Applies is true only when the client advertised
// the Tasks extension, so CORE-07 stream_sse (and other non-task tools/call)
// stays on the streaming path. When the upstream body is already a stream
// (SSE), OnResponse wraps it and records without withholding bytes.
func NewRecorder(store Store, maxTTL time.Duration) pipeline.ResponseHook {
	return recorder{store: store, maxTTL: maxTTL}
}

func (r recorder) Name() string { return "tasks.recorder" }

func (r recorder) Applies(ex *pipeline.Exchange) bool {
	return ex != nil && ex.Req != nil && ex.Req.Method == "tools/call" && requestsTasks(ex.Req)
}

func requestsTasks(req *mcp.Request) bool {
	if req == nil {
		return false
	}
	meta, err := req.Meta()
	if err != nil || meta.ClientCapabilities == nil {
		return false
	}
	raw, ok := meta.ClientCapabilities["extensions"]
	if !ok {
		return false
	}
	var exts map[string]json.RawMessage
	if json.Unmarshal(raw, &exts) != nil {
		return false
	}
	_, ok = exts[tasksExtension]
	return ok
}

func (r recorder) OnResponse(ctx context.Context, ex *pipeline.Exchange, resp *mcp.Response) error {
	if r.store == nil || resp == nil || ex == nil {
		return nil
	}
	if resp.Stream != nil {
		resp.Stream = &recordingStream{
			ReadCloser: resp.Stream,
			rec:        r,
			ex:         ex,
			ctx:        ctx,
		}
		return nil
	}
	result, ok, err := resp.Result()
	if err != nil || !ok {
		return nil
	}
	r.recordResult(ctx, ex, result)
	return nil
}

func (r recorder) recordResult(ctx context.Context, ex *pipeline.Exchange, result map[string]json.RawMessage) {
	taskID, ttlMs, ok := taskFields(result)
	if !ok {
		return
	}
	r.put(ctx, ex, taskID, ttlMs)
}

func (r recorder) put(ctx context.Context, ex *pipeline.Exchange, taskID string, ttlMs float64) {
	if r.store == nil || taskID == "" {
		return
	}
	ttl := r.maxTTL
	if ttlMs > 0 {
		parsed := time.Duration(ttlMs) * time.Millisecond
		if ttl <= 0 || parsed < ttl {
			ttl = parsed
		}
	}
	now := time.Now()
	routeID := ""
	if ex != nil && ex.Route != nil {
		routeID = ex.Route.ID
	}
	o := Ownership{
		RouteID:      routeID,
		TaskID:       taskID,
		PrincipalKey: principalKey(ex),
		CreatedAt:    now,
	}
	if ttl > 0 {
		o.ExpiresAt = now.Add(ttl)
	}
	_ = r.store.Put(ctx, o)
}

type recordingStream struct {
	io.ReadCloser
	rec recorder
	ex  *pipeline.Exchange
	ctx context.Context

	mu       sync.Mutex
	buf      []byte
	recorded bool
}

func (s *recordingStream) Read(p []byte) (int, error) {
	n, err := s.ReadCloser.Read(p)
	if n > 0 {
		s.observe(p[:n])
	}
	if errors.Is(err, io.EOF) {
		s.observe(nil)
	}
	return n, err
}

func (s *recordingStream) Close() error {
	s.observe(nil)
	return s.ReadCloser.Close()
}

func (s *recordingStream) observe(p []byte) {
	s.mu.Lock()
	if s.recorded {
		s.mu.Unlock()
		return
	}
	if len(p) > 0 {
		s.buf = appendBounded(s.buf, p, scanCap)
	}
	id, ttlMs, ok := extractTask(s.buf)
	if !ok {
		s.mu.Unlock()
		return
	}
	s.recorded = true
	s.mu.Unlock()
	s.rec.put(s.ctx, s.ex, id, ttlMs)
}

func appendBounded(dst, p []byte, cap int) []byte {
	if cap <= 0 {
		return nil
	}
	if len(p) >= cap {
		return append([]byte(nil), p[len(p)-cap:]...)
	}
	if len(dst)+len(p) > cap {
		keep := cap - len(p)
		dst = dst[len(dst)-keep:]
	}
	return append(dst, p...)
}

func extractTask(b []byte) (string, float64, bool) {
	if len(bytes.TrimSpace(b)) == 0 {
		return "", 0, false
	}
	for _, payload := range sseDataPayloads(b) {
		if id, ttl, ok := taskFromJSON(payload); ok {
			return id, ttl, true
		}
	}
	return taskFromJSON(b)
}

func sseDataPayloads(b []byte) [][]byte {
	var out [][]byte
	var data [][]byte
	for _, line := range bytes.Split(b, []byte("\n")) {
		line = bytes.TrimRight(line, "\r")
		if len(line) == 0 {
			if len(data) > 0 {
				out = append(out, bytes.Join(data, []byte("\n")))
				data = nil
			}
			continue
		}
		if bytes.HasPrefix(line, []byte("data:")) {
			data = append(data, bytes.TrimSpace(line[len("data:"):]))
		}
	}
	if len(data) > 0 {
		out = append(out, bytes.Join(data, []byte("\n")))
	}
	return out
}

func taskFromJSON(b []byte) (string, float64, bool) {
	var top map[string]json.RawMessage
	if json.Unmarshal(bytes.TrimSpace(b), &top) != nil {
		return "", 0, false
	}
	rawResult, ok := top["result"]
	if !ok {
		return "", 0, false
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(rawResult, &result) != nil {
		return "", 0, false
	}
	return taskFields(result)
}

func taskFields(result map[string]json.RawMessage) (string, float64, bool) {
	if result == nil {
		return "", 0, false
	}
	var resultType string
	if raw, found := result["resultType"]; found {
		_ = json.Unmarshal(raw, &resultType)
	}
	if resultType != "task" {
		return "", 0, false
	}
	var taskID string
	if raw, found := result["taskId"]; found {
		_ = json.Unmarshal(raw, &taskID)
	}
	if taskID == "" {
		return "", 0, false
	}
	var ttlMs float64
	if raw, found := result["ttlMs"]; found {
		_ = json.Unmarshal(raw, &ttlMs)
	}
	return taskID, ttlMs, true
}

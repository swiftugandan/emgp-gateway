package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	streamSSETool          = "stream_sse"
	ssrfRedirectTool       = "ssrf_redirect"
	streamCancelPoll       = 1500 * time.Millisecond
	streamFirstEventBudget = 400 * time.Millisecond
)

func (r *Runner) testSSEStreamCancellationAndBackpressure(ctx context.Context) outcome {
	if _, err := r.stats(ctx); err != nil {
		return skip("fixture control API is required to prove SSE cancellation and backpressure: " + err.Error())
	}
	nonce, err := newNonce()
	if err != nil {
		return errorOutcome("generate stream nonce: " + err.Error())
	}
	if out := r.assertSSEFraming(ctx, nonce+"-full"); out.status != "PASS" {
		return out
	}
	if out := r.assertSSEBackpressure(ctx, nonce+"-backpressure"); out.status != "PASS" {
		return out
	}
	if out := r.assertSSECancellation(ctx, nonce+"-cancel"); out.status != "PASS" {
		return out
	}
	return pass("SSE framing, heartbeat, cancellation propagation and bounded buffering observed",
		"content_type=text/event-stream",
		"heartbeat_forwarded=true",
		"upstream_cancelled=true",
		"first_event_not_buffered=true",
	)
}

func (r *Runner) assertSSEFraming(ctx context.Context, nonce string) outcome {
	streamCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := r.streamPost(streamCtx, "core-07-full", streamSSETool, map[string]any{"nonce": nonce, "mode": "full"})
	if err != nil {
		return fail("SSE framing request failed: " + err.Error())
	}
	defer resp.Body.Close()
	if !isEventStream(resp) {
		return failEvidence("gateway did not return an SSE response stream for stream_sse", fmt.Sprintf("content_type=%s", resp.Header.Get("Content-Type")), fmt.Sprintf("http_status=%d", resp.StatusCode))
	}
	var comments []string
	var events []sseEvent
	if err := parseSSE(resp.Body, func(c string) { comments = append(comments, c) }, func(ev sseEvent) bool {
		events = append(events, ev)
		return true
	}); err != nil {
		return fail("SSE parser failed: " + err.Error())
	}
	if !heartbeatPresent(comments) {
		return fail("fixture heartbeat SSE comment was not forwarded")
	}
	if len(events) < 2 {
		return fail(fmt.Sprintf("expected progress events and a final JSON-RPC result; got %d SSE events", len(events)))
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(events[len(events)-1].Data), &result); err != nil {
		return fail("final SSE event was not JSON: " + err.Error())
	}
	if fmt.Sprint(result["id"]) != "core-07-full" {
		return failEvidence("JSON-RPC response id was not preserved on the SSE stream", "response_id="+fmt.Sprint(result["id"]))
	}
	res, _ := result["result"].(map[string]any)
	if res == nil {
		return fail("final SSE event omitted a JSON-RPC result")
	}
	if !echoTextFromResult(res, "stream-complete:"+nonce) {
		return fail("fixture stream payload was not preserved through the gateway")
	}
	return pass("sse framing ok")
}

func (r *Runner) assertSSECancellation(ctx context.Context, nonce string) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats before cancellation: " + err.Error())
	}
	streamCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	resp, err := r.streamPost(streamCtx, "core-07-cancel", streamSSETool, map[string]any{"nonce": nonce, "mode": "cancel"})
	if err != nil {
		cancel()
		return fail("SSE cancellation request failed: " + err.Error())
	}
	gotEvent := false
	parseErr := parseSSE(resp.Body, nil, func(ev sseEvent) bool {
		if strings.TrimSpace(ev.Data) != "" {
			gotEvent = true
			return false
		}
		return true
	})
	_ = resp.Body.Close()
	cancel()
	if !gotEvent && parseErr != nil {
		return fail("SSE cancellation stream produced no event before close: " + parseErr.Error())
	}
	if !gotEvent {
		return fail("SSE cancellation stream produced no data event before the client disconnect")
	}

	deadline := time.Now().Add(streamCancelPoll)
	for {
		after, err := r.stats(ctx)
		if err != nil {
			return errorOutcome("read fixture stats after cancellation: " + err.Error())
		}
		if cancelCount(after, nonce) > cancelCount(before, nonce) {
			return pass("cancellation propagated")
		}
		if !time.Now().Before(deadline) {
			return failEvidence("client disconnect did not cancel the upstream SSE fixture stream", fmt.Sprintf("cancellations=%d", cancelCount(after, nonce)), fmt.Sprintf("stream_writes=%d", streamWriteCount(after, nonce)))
		}
		select {
		case <-ctx.Done():
			return errorOutcome("context cancelled while waiting for upstream cancellation: " + ctx.Err().Error())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (r *Runner) assertSSEBackpressure(ctx context.Context, nonce string) outcome {
	streamCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	started := time.Now()
	resp, err := r.streamPost(streamCtx, "core-07-backpressure", streamSSETool, map[string]any{"nonce": nonce, "mode": "backpressure"})
	if err != nil {
		return fail("SSE backpressure request failed: " + err.Error())
	}
	defer resp.Body.Close()
	if !isEventStream(resp) {
		return failEvidence("backpressure probe did not return an SSE stream", fmt.Sprintf("content_type=%s", resp.Header.Get("Content-Type")))
	}
	gotEvent := false
	parseErr := parseSSE(resp.Body, nil, func(ev sseEvent) bool {
		if strings.TrimSpace(ev.Data) != "" {
			gotEvent = true
			return false
		}
		return true
	})
	elapsed := time.Since(started)
	if !gotEvent {
		msg := "paced SSE probe produced no data event"
		if parseErr != nil {
			msg += ": " + parseErr.Error()
		}
		return fail(msg)
	}
	if elapsed > streamFirstEventBudget {
		return failEvidence("gateway withheld SSE events until later paced chunks were produced", fmt.Sprintf("first_event_after=%s", elapsed.Truncate(time.Millisecond)), fmt.Sprintf("budget=%s", streamFirstEventBudget))
	}
	return pass("first SSE event arrived before later paced chunks")
}

func (r *Runner) streamPost(ctx context.Context, id, tool string, args map[string]any) (*http.Response, error) {
	body := rpcRequest(id, "tools/call", tool, args, r.cfg.Gateway.ProtocolVersion)
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", tool)
	req.Header.Set("MCP-Protocol-Version", r.cfg.Gateway.ProtocolVersion)
	for k, v := range r.cfg.Gateway.Headers {
		if !strings.EqualFold(k, "Authorization") && !strings.EqualFold(k, "Host") &&
			!strings.EqualFold(k, "Mcp-Method") && !strings.EqualFold(k, "Mcp-Name") &&
			!strings.EqualFold(k, "MCP-Protocol-Version") {
			req.Header.Set(k, v)
		}
	}
	if token := r.cfg.Token(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{
		Transport: &http.Transport{DisableCompression: true, Proxy: http.ProxyFromEnvironment},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func isEventStream(resp *http.Response) bool {
	if resp == nil || resp.StatusCode != http.StatusOK {
		return false
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	return strings.Contains(ct, "text/event-stream")
}

func heartbeatPresent(comments []string) bool {
	for _, c := range comments {
		if strings.Contains(strings.ToLower(c), "heartbeat") {
			return true
		}
	}
	return false
}

func echoTextFromResult(result map[string]any, want string) bool {
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		return false
	}
	first, _ := content[0].(map[string]any)
	return first["text"] == want
}

func cancelCount(s fixtureStats, nonce string) int {
	if s.Cancellations == nil {
		return 0
	}
	return s.Cancellations[nonce]
}

func streamWriteCount(s fixtureStats, nonce string) int {
	if s.StreamWrites == nil {
		return 0
	}
	return s.StreamWrites[nonce]
}

package fixture

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const (
	streamHeartbeat       = "heartbeat"
	streamFullChunks      = 3
	streamCancelMaxChunks = 40
	streamCancelInterval  = 25 * time.Millisecond
	streamPaceChunks      = 4
	streamPaceInterval    = 250 * time.Millisecond
)

func (s *Server) handleStreamSSE(w http.ResponseWriter, r *http.Request, req request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, req.ID, -32603, "fixture HTTP response does not support flushing")
		return
	}
	args, _ := req.Params["arguments"].(map[string]any)
	nonce, _ := args["nonce"].(string)
	if nonce == "" {
		nonce = "_missing_nonce"
	}
	mode, _ := args["mode"].(string)
	if mode == "" {
		mode = "full"
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	if err := writeSSEComment(w, flusher, streamHeartbeat); err != nil {
		s.noteStreamCancel(nonce)
		return
	}
	switch mode {
	case "cancel":
		s.streamUntilCancel(w, flusher, r, nonce)
	case "backpressure":
		s.streamPaced(w, flusher, r, nonce)
	default:
		s.streamFull(w, flusher, r, req.ID, nonce)
	}
}

func (s *Server) streamFull(w http.ResponseWriter, flusher http.Flusher, r *http.Request, id any, nonce string) {
	for i := 1; i <= streamFullChunks; i++ {
		if r.Context().Err() != nil {
			s.noteStreamCancel(nonce)
			return
		}
		if err := writeSSEJSON(w, flusher, progressEvent(nonce, i, streamFullChunks)); err != nil {
			s.noteStreamCancel(nonce)
			return
		}
		s.noteStreamWrite(nonce)
	}
	if r.Context().Err() != nil {
		s.noteStreamCancel(nonce)
		return
	}
	result := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"resultType": "complete",
			"content":    []any{map[string]any{"type": "text", "text": "stream-complete:" + nonce}},
			"isError":    false,
		},
	}
	if err := writeSSEJSON(w, flusher, result); err != nil {
		s.noteStreamCancel(nonce)
		return
	}
	s.noteStreamWrite(nonce)
}

func (s *Server) streamUntilCancel(w http.ResponseWriter, flusher http.Flusher, r *http.Request, nonce string) {
	ticker := time.NewTicker(streamCancelInterval)
	defer ticker.Stop()
	for i := 1; i <= streamCancelMaxChunks; i++ {
		select {
		case <-r.Context().Done():
			s.noteStreamCancel(nonce)
			return
		case <-ticker.C:
		}
		if err := writeSSEJSON(w, flusher, progressEvent(nonce, i, streamCancelMaxChunks)); err != nil {
			s.noteStreamCancel(nonce)
			return
		}
		s.noteStreamWrite(nonce)
	}
}

func (s *Server) streamPaced(w http.ResponseWriter, flusher http.Flusher, r *http.Request, nonce string) {
	for i := 1; i <= streamPaceChunks; i++ {
		if r.Context().Err() != nil {
			s.noteStreamCancel(nonce)
			return
		}
		if err := writeSSEJSON(w, flusher, progressEvent(nonce, i, streamPaceChunks)); err != nil {
			s.noteStreamCancel(nonce)
			return
		}
		s.noteStreamWrite(nonce)
		if i < streamPaceChunks {
			select {
			case <-r.Context().Done():
				s.noteStreamCancel(nonce)
				return
			case <-time.After(streamPaceInterval):
			}
		}
	}
}

func writeSSEComment(w http.ResponseWriter, flusher http.Flusher, comment string) error {
	if _, err := fmt.Fprintf(w, ": %s\n\n", comment); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func writeSSEJSON(w http.ResponseWriter, flusher http.Flusher, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: message\ndata: %s\n\n", raw); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func progressEvent(nonce string, progress, total int) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/progress",
		"params":  map[string]any{"progressToken": nonce, "progress": progress, "total": total},
	}
}

func (s *Server) noteStreamCancel(nonce string) {
	s.mu.Lock()
	s.cancels[nonce]++
	s.last["streamNonce"] = nonce
	s.last["streamCancelled"] = true
	s.mu.Unlock()
}

func (s *Server) noteStreamWrite(nonce string) {
	s.mu.Lock()
	s.streamWrites[nonce]++
	s.last["streamNonce"] = nonce
	s.mu.Unlock()
}

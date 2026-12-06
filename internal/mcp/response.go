package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

// Response is an upstream MCP HTTP response. Raw is the full JSON body when
// buffered. Stream is set for passthrough (SSE or unbuffered JSON).
type Response struct {
	HTTPStatus  int
	Header      http.Header
	ContentType string
	Raw         []byte
	Stream      io.ReadCloser
	dirty       bool
	result      map[string]json.RawMessage
}

// Result returns the JSON-RPC result object for a buffered response.
func (r *Response) Result() (map[string]json.RawMessage, bool, error) {
	if r == nil || r.Stream != nil {
		return nil, false, nil
	}
	if r.result != nil {
		return r.result, true, nil
	}
	if len(bytes.TrimSpace(r.Raw)) == 0 {
		return nil, false, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(r.Raw, &top); err != nil {
		return nil, false, gwerr.Internal(err)
	}
	rawResult, ok := top["result"]
	if !ok {
		return nil, false, nil
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(rawResult, &result); err != nil {
		return nil, false, gwerr.Internal(err)
	}
	r.result = result
	return result, true, nil
}

// SetResultField replaces one result member and marks the response dirty.
func (r *Response) SetResultField(key string, v any) error {
	if r == nil || r.Stream != nil {
		return gwerr.Internal(nil)
	}
	result, _, err := r.Result()
	if err != nil {
		return err
	}
	if result == nil {
		result = map[string]json.RawMessage{}
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return gwerr.Internal(err)
	}
	result[key] = encoded
	r.result = result
	r.dirty = true
	return nil
}

// Bytes returns Raw when the response has not been mutated, otherwise a re-encoded body.
func (r *Response) Bytes() ([]byte, error) {
	if r == nil {
		return nil, gwerr.Internal(nil)
	}
	if !r.dirty {
		return r.Raw, nil
	}
	var top map[string]json.RawMessage
	if len(r.Raw) > 0 {
		if err := json.Unmarshal(r.Raw, &top); err != nil {
			return nil, gwerr.Internal(err)
		}
	} else {
		top = map[string]json.RawMessage{
			"jsonrpc": json.RawMessage(`"2.0"`),
		}
	}
	encoded, err := json.Marshal(r.result)
	if err != nil {
		return nil, gwerr.Internal(err)
	}
	top["result"] = encoded
	return json.Marshal(top)
}

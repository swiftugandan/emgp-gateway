package mcp

import (
	"bytes"
	"encoding/json"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

const protocolVersionMetaKey = "io.modelcontextprotocol/protocolVersion"
const clientCapabilitiesMetaKey = "io.modelcontextprotocol/clientCapabilities"

// Request is a parsed JSON-RPC 2.0 request. Raw is the exact inbound bytes.
type Request struct {
	JSONRPC string
	ID      json.RawMessage // nil for notifications
	Method  string
	Params  map[string]json.RawMessage
	Raw     []byte
	dirty   bool
}

// ParseRequest parses a single JSON-RPC 2.0 request object.
// Batches are rejected. Failures return *gwerr.Error.
func ParseRequest(b []byte) (*Request, error) {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 {
		return nil, gwerr.InvalidRequest("empty request body", "Send a JSON-RPC 2.0 object.")
	}
	if trimmed[0] == '[' {
		return nil, gwerr.InvalidRequest("JSON-RPC batches are not supported", "Send a single JSON-RPC 2.0 object, not an array.")
	}
	if trimmed[0] != '{' {
		return nil, gwerr.ParseError(nil)
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var top map[string]json.RawMessage
	if err := dec.Decode(&top); err != nil {
		return nil, gwerr.ParseError(err)
	}
	if dec.More() {
		return nil, gwerr.InvalidRequest("multiple JSON values in body", "Send exactly one JSON-RPC object.")
	}

	req := &Request{Raw: append([]byte(nil), b...), Params: map[string]json.RawMessage{}}

	rawJSONRPC, ok := top["jsonrpc"]
	if !ok {
		return nil, gwerr.InvalidRequest("missing jsonrpc", "Set jsonrpc to \"2.0\".")
	}
	if err := json.Unmarshal(rawJSONRPC, &req.JSONRPC); err != nil {
		return nil, gwerr.InvalidRequest("jsonrpc must be a string", "Set jsonrpc to \"2.0\".")
	}
	if req.JSONRPC != "2.0" {
		return nil, gwerr.InvalidRequest("jsonrpc must be 2.0", "Set jsonrpc to \"2.0\".")
	}

	if rawMethod, ok := top["method"]; ok {
		if err := json.Unmarshal(rawMethod, &req.Method); err != nil || req.Method == "" {
			return nil, gwerr.InvalidRequest("method must be a non-empty string", "Set method to an MCP method name.")
		}
	} else {
		return nil, gwerr.InvalidRequest("missing method", "Set method to an MCP method name.")
	}

	if rawID, ok := top["id"]; ok {
		req.ID = append(json.RawMessage(nil), rawID...)
	}

	if rawParams, ok := top["params"]; ok {
		pt := bytes.TrimSpace(rawParams)
		if len(pt) == 0 || pt[0] != '{' {
			return nil, gwerr.InvalidRequest("params must be an object", "Do not send params as an array or primitive.")
		}
		if err := json.Unmarshal(rawParams, &req.Params); err != nil {
			return nil, gwerr.InvalidRequest("params must be an object", "Do not send params as an array or primitive.")
		}
		if req.Params == nil {
			req.Params = map[string]json.RawMessage{}
		}
	}
	return req, nil
}

func (r *Request) StringParam(key string) (string, bool) {
	if r == nil || r.Params == nil {
		return "", false
	}
	raw, ok := r.Params[key]
	if !ok {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func (r *Request) IsNotification() bool {
	return r == nil || len(r.ID) == 0
}

// Meta returns params._meta.
func (r *Request) Meta() (Meta, error) {
	if r == nil || r.Params == nil {
		return Meta{}, nil
	}
	raw, ok := r.Params["_meta"]
	if !ok {
		return Meta{}, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return Meta{}, gwerr.InvalidRequest("params._meta must be an object", "Send _meta as a JSON object.")
	}
	m := Meta{}
	if v, ok := obj[protocolVersionMetaKey]; ok {
		if err := json.Unmarshal(v, &m.ProtocolVersion); err != nil {
			return Meta{}, gwerr.InvalidRequest("protocolVersion meta must be a string", "Set _meta[\""+protocolVersionMetaKey+"\"] to a protocol date string.")
		}
	}
	if v, ok := obj[clientCapabilitiesMetaKey]; ok {
		var caps map[string]json.RawMessage
		if err := json.Unmarshal(v, &caps); err != nil {
			return Meta{}, gwerr.InvalidRequest("clientCapabilities meta must be an object", "Set _meta[\""+clientCapabilitiesMetaKey+"\"] to an object.")
		}
		m.ClientCapabilities = caps
	}
	return m, nil
}

// SetParam replaces a top-level params member and marks the request dirty.
func (r *Request) SetParam(key string, v any) error {
	if r == nil {
		return gwerr.Internal(nil)
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return gwerr.Internal(err)
	}
	if r.Params == nil {
		r.Params = map[string]json.RawMessage{}
	}
	r.Params[key] = encoded
	r.dirty = true
	return nil
}

// Bytes returns Raw when the request has not been mutated, otherwise a re-encoded body.
func (r *Request) Bytes() ([]byte, error) {
	if r == nil {
		return nil, gwerr.Internal(nil)
	}
	if !r.dirty && r.Raw != nil {
		return r.Raw, nil
	}
	top := map[string]any{
		"jsonrpc": r.JSONRPC,
		"method":  r.Method,
	}
	if len(r.ID) > 0 {
		top["id"] = r.ID
	}
	if len(r.Params) > 0 {
		params := make(map[string]json.RawMessage, len(r.Params))
		for k, v := range r.Params {
			params[k] = v
		}
		top["params"] = params
	}
	return json.Marshal(top)
}

type Meta struct {
	ProtocolVersion    string
	ClientCapabilities map[string]json.RawMessage
}

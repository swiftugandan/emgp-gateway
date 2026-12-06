package pipeline

import (
	"net/http"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

// TransportHeaders are the MCP transport headers as received, before validation.
type TransportHeaders struct {
	ProtocolVersion    string
	Method             string
	Name               string
	HasProtocolVersion bool
	HasMethod          bool
	HasName            bool
}

// Exchange is the per-request state. HTTP is read-only for stages. Route is an
// immutable snapshot. Req is nil during PhaseAuthenticate.
type Exchange struct {
	RequestID      string
	TraceID        string
	Received       time.Time
	HTTP           *http.Request
	Route          *config.Route
	Transport      TransportHeaders
	Req            *mcp.Request
	Principal      *identity.Principal
	UpstreamCalled bool
	ConfigDigest   string
	attrs          map[any]any
}

// Set stores stage-private scratch. Keys should be unexported typed values
// defined in the stage's own package.
func (e *Exchange) Set(key, v any) {
	if e.attrs == nil {
		e.attrs = make(map[any]any)
	}
	e.attrs[key] = v
}

func (e *Exchange) Get(key any) (any, bool) {
	if e == nil || e.attrs == nil {
		return nil, false
	}
	v, ok := e.attrs[key]
	return v, ok
}

func ReadTransportHeaders(r *http.Request) TransportHeaders {
	h := TransportHeaders{}
	if r == nil {
		return h
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" {
		h.ProtocolVersion = v
		h.HasProtocolVersion = true
	}
	if v := r.Header.Get("Mcp-Method"); v != "" {
		h.Method = v
		h.HasMethod = true
	}
	if v := r.Header.Get("Mcp-Name"); v != "" {
		h.Name = v
		h.HasName = true
	}
	return h
}

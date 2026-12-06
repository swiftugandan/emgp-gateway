package audit

import (
	"context"
	"time"
)

type Outcome string

const (
	OutcomeAllow Outcome = "allow"
	OutcomeDeny  Outcome = "deny"
	OutcomeError Outcome = "error"
)

// Event is one audit record per request. It must never contain tokens,
// Authorization headers, bodies, arguments or cursors.
type Event struct {
	Time            time.Time `json:"time"`
	RequestID       string    `json:"request_id"`
	RPCID           string    `json:"rpc_id,omitempty"`
	TraceID         string    `json:"trace_id,omitempty"`
	Route           string    `json:"route"`
	Method          string    `json:"method,omitempty"`
	Name            string    `json:"name,omitempty"`
	PrincipalKey    string    `json:"principal_key,omitempty"`
	Subject         string    `json:"subject,omitempty"`
	ClientID        string    `json:"client_id,omitempty"`
	PrincipalType   string    `json:"principal_type,omitempty"`
	Outcome         Outcome   `json:"outcome"`
	Reason          string    `json:"reason,omitempty"`
	Stage           string    `json:"stage,omitempty"`
	HTTPStatus      int       `json:"http_status"`
	RPCCode         int       `json:"rpc_code,omitempty"`
	UpstreamCalled  bool      `json:"upstream_called"`
	UpstreamStatus  int       `json:"upstream_status,omitempty"`
	DurationMS      float64   `json:"duration_ms"`
	ProtocolVersion string    `json:"protocol_version,omitempty"`
	GatewayVersion  string    `json:"gateway_version"`
	ConfigDigest    string    `json:"config_digest"`
}

type Sink interface {
	Write(ctx context.Context, e Event) error
	Close() error
}

type Reader interface {
	Recent(limit int, filter Filter) []Event
}

type Filter struct {
	Outcome Outcome
	Reason  string
	Route   string
}

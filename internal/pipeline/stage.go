package pipeline

import (
	"context"
	"log/slog"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

// Stage is a request-path check. Stages MUST NOT perform upstream MCP requests.
type Stage interface {
	Name() string
	Phase() Phase
	Handle(ctx context.Context, ex *Exchange) error
}

// ResponseHook inspects or mutates a buffered upstream response.
// Applies lets the Forwarder decide whether to buffer (bounded) or stream.
type ResponseHook interface {
	Name() string
	Applies(ex *Exchange) bool
	OnResponse(ctx context.Context, ex *Exchange, resp *mcp.Response) error
}

// Forwarder is the only component that may contact the upstream MCP server.
type Forwarder interface {
	Forward(ctx context.Context, ex *Exchange, buffer bool) (*mcp.Response, error)
}

// ForwarderFunc adapts a function to Forwarder.
type ForwarderFunc func(ctx context.Context, ex *Exchange, buffer bool) (*mcp.Response, error)

func (f ForwarderFunc) Forward(ctx context.Context, ex *Exchange, buffer bool) (*mcp.Response, error) {
	return f(ctx, ex, buffer)
}

type ChainOptions struct {
	Stages          []Stage
	Hooks           []ResponseHook
	Forwarder       Forwarder
	Audit           audit.Sink
	Metrics         telemetry.Metrics
	Tracer          telemetry.Tracer
	Logger          *slog.Logger
	MaxRequestBytes func(*config.Route) int64
	ConfigDigest    string
	GatewayVersion  string
}

// NopStage is a pass-through used by F0 stubs until a workstream replaces it.
type NopStage struct {
	N string
	P Phase
}

func (s NopStage) Name() string { return s.N }
func (s NopStage) Phase() Phase { return s.P }
func (s NopStage) Handle(context.Context, *Exchange) error {
	return nil
}

// NopHook never applies, so the Forwarder can stream.
type NopHook struct {
	N string
}

func (h NopHook) Name() string                 { return h.N }
func (h NopHook) Applies(*Exchange) bool       { return false }
func (h NopHook) OnResponse(context.Context, *Exchange, *mcp.Response) error {
	return nil
}

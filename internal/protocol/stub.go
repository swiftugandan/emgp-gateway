package protocol

import (
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

// NewTransportStage is implemented by workstream A. F0 returns a pass-through.
func NewTransportStage(cfg config.Protocol) pipeline.Stage {
	_ = cfg
	return pipeline.NopStage{N: "protocol.transport", P: pipeline.PhaseTransport}
}

// NewDiscoverFilter is implemented by workstream A. F0 returns a hook that
// never applies, so responses stream.
func NewDiscoverFilter(route *config.Route) pipeline.ResponseHook {
	_ = route
	return pipeline.NopHook{N: "protocol.discover"}
}

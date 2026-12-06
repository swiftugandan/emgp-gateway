package protocol

import (
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

// NewDiscoverFilter is filled in by A-3. Until then it never applies, so
// responses stream.
func NewDiscoverFilter(route *config.Route) pipeline.ResponseHook {
	_ = route
	return pipeline.NopHook{N: "protocol.discover"}
}

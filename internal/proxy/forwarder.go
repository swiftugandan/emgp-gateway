package proxy

import (
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type ForwarderOptions struct {
	Timeout          config.Duration
	MaxResponseBytes int64
}

// NewForwarder builds a pipeline.Forwarder for one route. The F0 contract
// commit provides the signature; the body is filled in F0-5.
func NewForwarder(route *config.Route, cred CredentialSource, opts ForwarderOptions) (pipeline.Forwarder, error) {
	if cred == nil {
		cred = NewNone()
	}
	return newStubForwarder(route, cred, opts), nil
}

package proxy

import (
	"context"
	"fmt"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

// stubForwarder is replaced by the real HTTP forwarder in F0-5. Tests inject
// their own Forwarder. Production wiring still compiles against NewForwarder.
type stubForwarder struct {
	route *config.Route
	cred  CredentialSource
}

func newStubForwarder(route *config.Route, cred CredentialSource, _ ForwarderOptions) pipeline.Forwarder {
	return stubForwarder{route: route, cred: cred}
}

func (f stubForwarder) Forward(context.Context, *pipeline.Exchange, bool) (*mcp.Response, error) {
	return nil, gwerr.UpstreamUnavailable(fmt.Errorf("proxy forwarder stub: not implemented"))
}

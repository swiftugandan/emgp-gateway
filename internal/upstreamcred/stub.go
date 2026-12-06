package upstreamcred

import (
	"fmt"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
)

// New is implemented by workstream B. F0 always returns the none source so
// inbound credentials are never forwarded. Static and oauth_client_credentials
// replace this body.
func New(cred config.Credential) (proxy.CredentialSource, error) {
	switch cred.Type {
	case "", "none":
		return proxy.NewNone(), nil
	case "static", "oauth_client_credentials":
		return proxy.NewNone(), nil
	default:
		return nil, fmt.Errorf("upstreamcred: unknown type %q", cred.Type)
	}
}

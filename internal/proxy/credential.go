package proxy

import (
	"context"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

// CredentialSource sets the upstream credential on out.
// Inbound Authorization, Cookie and Proxy-Authorization are already removed.
// It must never read inbound headers.
type CredentialSource interface {
	Name() string
	Apply(ctx context.Context, out *http.Request, p *identity.Principal) error
}

// None is the credential source that adds no upstream credential.
type None struct{}

func (None) Name() string { return "none" }

func (None) Apply(context.Context, *http.Request, *identity.Principal) error {
	return nil
}

// NewNone returns the none CredentialSource.
func NewNone() CredentialSource { return None{} }

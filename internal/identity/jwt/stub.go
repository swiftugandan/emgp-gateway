package jwt

import (
	"context"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type nopAuthenticator struct{}

func (nopAuthenticator) Authenticate(context.Context, *http.Request, *config.Route) (*identity.Principal, error) {
	return nil, nil
}

// NewAuthenticator is implemented by workstream B. F0 returns a pass-through
// that leaves the caller anonymous.
func NewAuthenticator(cfg config.Auth) identity.Authenticator {
	_ = cfg
	return nopAuthenticator{}
}

package authz

import (
	"context"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type nopAuthorizer struct{}

func (nopAuthorizer) Authorize(context.Context, *identity.Principal, Operation, *config.Route) error {
	return nil
}

// NewScopeAuthorizer is implemented by workstream B. F0 allows every request.
func NewScopeAuthorizer(cfg config.Config) Authorizer {
	_ = cfg
	return nopAuthorizer{}
}

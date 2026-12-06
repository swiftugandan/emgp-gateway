package authz

import (
	"context"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type Operation struct {
	RouteID string
	Method  string
	Name    string
}

// Authorizer checks that the principal has the scopes for (route, method, name).
// A nil principal must produce 401 missing_token. Lacking scope must produce
// 403 insufficient_scope. Any internal error must deny (fail closed).
type Authorizer interface {
	Authorize(ctx context.Context, p *identity.Principal, op Operation, route *config.Route) error
}

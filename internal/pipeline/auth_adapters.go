package pipeline

import (
	"context"

	"github.com/swiftugandan/emgp-gateway/internal/authz"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

// AuthenticateStage wraps identity.Authenticator as a PhaseAuthenticate stage.
type AuthenticateStage struct {
	Auth identity.Authenticator
}

func (s AuthenticateStage) Name() string { return "authenticate" }
func (s AuthenticateStage) Phase() Phase { return PhaseAuthenticate }

func (s AuthenticateStage) Handle(ctx context.Context, ex *Exchange) error {
	if s.Auth == nil {
		return nil
	}
	p, err := s.Auth.Authenticate(ctx, ex.HTTP, ex.Route)
	if err != nil {
		return err
	}
	ex.Principal = p
	return nil
}

// AuthorizeStage wraps authz.Authorizer as a PhaseAuthorize stage.
type AuthorizeStage struct {
	Authz authz.Authorizer
}

func (s AuthorizeStage) Name() string { return "authorize" }
func (s AuthorizeStage) Phase() Phase { return PhaseAuthorize }

func (s AuthorizeStage) Handle(ctx context.Context, ex *Exchange) error {
	if s.Authz == nil {
		return nil
	}
	err := s.Authz.Authorize(ctx, ex.Principal, operationFrom(ex), ex.Route)
	if err == nil {
		return nil
	}
	if ge, ok := gwerr.As(err); ok {
		return ge
	}
	return gwerr.Internal(err)
}

func operationFrom(ex *Exchange) authz.Operation {
	var op authz.Operation
	if ex == nil {
		return op
	}
	if ex.Route != nil {
		op.RouteID = ex.Route.ID
	}
	if ex.Req != nil {
		op.Method = ex.Req.Method
		if param, _ := mcp.NameParam(ex.Req.Method); param != "" {
			op.Name, _ = ex.Req.StringParam(param)
		}
	}
	return op
}

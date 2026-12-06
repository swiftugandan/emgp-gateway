package testutil

import (
	"context"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

// FakeAuthenticator returns Principal if set, otherwise anonymous.
type FakeAuthenticator struct {
	Principal *identity.Principal
	Err       error
}

func (f FakeAuthenticator) Authenticate(context.Context, *http.Request, *config.Route) (*identity.Principal, error) {
	return f.Principal, f.Err
}

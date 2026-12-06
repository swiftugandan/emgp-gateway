package authz

import (
	"context"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestNopAllows(t *testing.T) {
	a := NewScopeAuthorizer(config.Config{})
	if err := a.Authorize(context.Background(), nil, Operation{}, nil); err != nil {
		t.Fatal(err)
	}
}

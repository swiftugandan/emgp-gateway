package introspection_test

import (
	"errors"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity/introspection"
)

func TestErrorAsError(t *testing.T) {
	if (*introspection.Error)(nil).Error() != "" {
		t.Fatal("nil error")
	}
	e := &introspection.Error{Kind: introspection.KindFetch, Msg: "introspection: request failed"}
	if e.Error() != "introspection: request failed" {
		t.Fatalf("%q", e.Error())
	}
	got, ok := introspection.AsError(e)
	if !ok || got.Kind != introspection.KindFetch {
		t.Fatalf("%v %v", got, ok)
	}
	if _, ok := introspection.AsError(errors.New("plain")); ok {
		t.Fatal("plain")
	}
	_, err := introspection.New(config.Revocation{IntrospectionURL: "ftp://127.0.0.1/x"})
	if kindOf(err) != introspection.KindURL {
		t.Fatalf("%v", err)
	}
}

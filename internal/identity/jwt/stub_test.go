package jwt

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestNopAuthenticator(t *testing.T) {
	a := NewAuthenticator(config.Auth{Mode: "none"})
	p, err := a.Authenticate(context.Background(), httptest.NewRequest("GET", "/", nil), nil)
	if err != nil || p != nil {
		t.Fatalf("%v %v", p, err)
	}
}

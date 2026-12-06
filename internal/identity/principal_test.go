package identity_test

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

func TestPrincipalKeyStableAndNonReversible(t *testing.T) {
	p := &identity.Principal{Issuer: "http://as", Subject: "user:emgp-alice"}
	k1 := p.Key()
	k2 := p.Key()
	if k1 == "" || k1 != k2 {
		t.Fatalf("unstable key %q %q", k1, k2)
	}
	if k1 == p.Subject || k1 == p.Issuer {
		t.Fatal("key must not be reversible to subject")
	}
	other := &identity.Principal{Issuer: "http://as", Subject: "user:emgp-bob"}
	if other.Key() == k1 {
		t.Fatal("distinct principals share a key")
	}
}

func TestHasScopes(t *testing.T) {
	p := &identity.Principal{Scopes: []string{"mcp:read", "mcp:write"}}
	if !p.HasScopes("mcp:read") || !p.HasScopes("mcp:read", "mcp:write") {
		t.Fatal("expected scopes present")
	}
	if p.HasScopes("mcp:unrelated") {
		t.Fatal("unrelated scope")
	}
	if (*identity.Principal)(nil).Key() != "" {
		t.Fatal("nil key")
	}
	if (*identity.Principal)(nil).HasScopes("mcp:read") {
		t.Fatal("nil principal")
	}
	if !(*identity.Principal)(nil).HasScopes() {
		t.Fatal("nil principal has no required scopes")
	}
}

func TestNormalizeScopes(t *testing.T) {
	p := &identity.Principal{Scopes: []string{"b", "a", "a", ""}}
	p.NormalizeScopes()
	if len(p.Scopes) != 2 || p.Scopes[0] != "a" || p.Scopes[1] != "b" {
		t.Fatalf("%v", p.Scopes)
	}
	(*identity.Principal)(nil).NormalizeScopes()
}

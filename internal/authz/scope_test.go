package authz_test

import (
	"context"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/authz"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

func alice(scopes ...string) *identity.Principal {
	return &identity.Principal{
		Issuer:  "http://127.0.0.1:8092/as",
		Subject: "user:emgp-alice",
		Type:    identity.PrincipalUser,
		Scopes:  scopes,
	}
}

func route() *config.Route {
	return &config.Route{
		ID:       "fixture",
		Path:     "/mcp",
		Resource: "http://127.0.0.1:8080/mcp",
		Policy: config.Policy{
			DefaultScopes: []string{"mcp:read"},
			Tools: map[string]config.OpPolicy{
				"protected_action": {Scopes: []string{"mcp:read"}},
				"admin_only":       {Scopes: []string{"mcp:admin"}},
			},
			Prompts: map[string]config.OpPolicy{
				"secret": {Scopes: []string{"mcp:prompt"}},
			},
			Resources: map[string]config.OpPolicy{
				"file://vault/":      {Scopes: []string{"mcp:vault"}},
				"file://vault/deep/": {Scopes: []string{"mcp:vault-deep"}},
			},
			Methods: map[string]config.OpPolicy{
				"tools/list": {Scopes: []string{"mcp:list"}},
			},
		},
	}
}

func TestNilPrincipalMissingToken(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{})
	err := a.Authorize(context.Background(), nil, authz.Operation{Method: "tools/call", Name: "protected_action"}, route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonMissingToken || ge.HTTPStatus != 401 {
		t.Fatalf("%+v", ge)
	}
	if !strings.Contains(ge.WWWAuthenticate, `resource_metadata="http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatal(ge.WWWAuthenticate)
	}
}

func TestProtectedActionScope(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{})
	op := authz.Operation{Method: "tools/call", Name: "protected_action"}
	if err := a.Authorize(context.Background(), alice("mcp:read"), op, route()); err != nil {
		t.Fatal(err)
	}
	err := a.Authorize(context.Background(), alice("mcp:unrelated"), op, route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInsufficientScope || ge.HTTPStatus != 403 {
		t.Fatalf("%+v", ge)
	}
	if !strings.Contains(ge.WWWAuthenticate, `error="insufficient_scope"`) || !strings.Contains(ge.WWWAuthenticate, `scope="mcp:read"`) {
		t.Fatal(ge.WWWAuthenticate)
	}
	got, _ := ge.Data["required_scopes"].([]string)
	if len(got) != 1 || got[0] != "mcp:read" {
		t.Fatalf("%v", ge.Data)
	}
}

func TestOverrides(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{})
	rt := route()
	if err := a.Authorize(context.Background(), alice("mcp:admin"), authz.Operation{Method: "tools/call", Name: "admin_only"}, rt); err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(context.Background(), alice("mcp:read"), authz.Operation{Method: "tools/call", Name: "admin_only"}, rt); err == nil {
		t.Fatal("admin_only must require mcp:admin")
	}
	if err := a.Authorize(context.Background(), alice("mcp:prompt"), authz.Operation{Method: "prompts/get", Name: "secret"}, rt); err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(context.Background(), alice("mcp:vault-deep"), authz.Operation{Method: "resources/read", Name: "file://vault/deep/x"}, rt); err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(context.Background(), alice("mcp:vault"), authz.Operation{Method: "resources/read", Name: "file://vault/deep/x"}, rt); err == nil {
		t.Fatal("longest prefix must win")
	}
	if err := a.Authorize(context.Background(), alice("mcp:vault"), authz.Operation{Method: "resources/read", Name: "file://vault/a"}, rt); err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(context.Background(), alice("mcp:vault"), authz.Operation{Method: "resources/read", Name: "file://vault-evil/x"}, rt); err == nil {
		t.Fatal("prefix must not match vault-evil")
	}
	rt.Policy.Resources["file://vault"] = config.OpPolicy{Scopes: []string{"mcp:vault-root"}}
	if err := a.Authorize(context.Background(), alice("mcp:vault-root"), authz.Operation{Method: "resources/read", Name: "file://vault"}, rt); err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(context.Background(), alice("mcp:vault-root"), authz.Operation{Method: "resources/read", Name: "file://vault-evil"}, rt); err == nil {
		t.Fatal("exact prefix must not match vault-evil")
	}
	if err := a.Authorize(context.Background(), alice("mcp:list"), authz.Operation{Method: "tools/list"}, rt); err != nil {
		t.Fatal(err)
	}
	if err := a.Authorize(context.Background(), alice("mcp:read"), authz.Operation{Method: "tools/list"}, rt); err == nil {
		t.Fatal("method override")
	}
	if err := a.Authorize(context.Background(), alice("mcp:read"), authz.Operation{Method: "skills/get", Name: "x"}, rt); err != nil {
		t.Fatal(err)
	}
}

func TestClientAndEMAPrincipals(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{})
	op := authz.Operation{Method: "tools/call", Name: "protected_action"}
	client := &identity.Principal{Subject: "emgp-resource-server-client", Type: identity.PrincipalClient, Scopes: []string{"mcp:read"}}
	if err := a.Authorize(context.Background(), client, op, route()); err != nil {
		t.Fatal(err)
	}
	ema := alice("mcp:read")
	ema.AuthnMethod = "enterprise-managed-authorization"
	if err := a.Authorize(context.Background(), ema, op, route()); err != nil {
		t.Fatal(err)
	}
}

func TestFailClosedNilRoute(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{Servers: []config.Route{*route()}})
	err := a.Authorize(context.Background(), alice("mcp:read"), authz.Operation{Method: "tools/call", Name: "protected_action"}, nil)
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInsufficientScope {
		t.Fatalf("%+v", ge)
	}
	err = a.Authorize(context.Background(), alice("mcp:read"), authz.Operation{RouteID: "fixture", Method: "tools/call", Name: "protected_action"}, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestEmptyRequiredAllowsAuthenticated(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{})
	rt := &config.Route{ID: "x", Resource: "http://127.0.0.1:8080/mcp"}
	if err := a.Authorize(context.Background(), alice(), authz.Operation{Method: "tools/list"}, rt); err != nil {
		t.Fatal(err)
	}
}

func TestModeNoneAllowsAnonymous(t *testing.T) {
	a := authz.NewScopeAuthorizer(config.Config{Auth: config.Auth{Mode: "none"}})
	if err := a.Authorize(context.Background(), nil, authz.Operation{Method: "tools/call", Name: "protected_action"}, route()); err != nil {
		t.Fatal(err)
	}
}

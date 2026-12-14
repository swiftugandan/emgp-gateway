package gwerr_test

import (
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

const meta = `http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp`

func TestMissingTokenChallenge(t *testing.T) {
	e := gwerr.MissingToken(meta)
	if e.HTTPStatus != 401 || e.RPCCode != gwerr.RPCUnauthorized || e.Reason != gwerr.ReasonMissingToken {
		t.Fatalf("%+v", e)
	}
	want := `Bearer resource_metadata="` + meta + `"`
	if e.WWWAuthenticate != want {
		t.Fatalf("got %q want %q", e.WWWAuthenticate, want)
	}
	if strings.Contains(e.WWWAuthenticate, "error=") {
		t.Fatal(e.WWWAuthenticate)
	}
}

func TestInvalidTokenChallenge(t *testing.T) {
	e := gwerr.InvalidToken("token is expired", meta)
	if e.HTTPStatus != 401 || e.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("%+v", e)
	}
	want := `Bearer error="invalid_token", error_description="token is expired", resource_metadata="` + meta + `"`
	if e.WWWAuthenticate != want {
		t.Fatalf("got %q want %q", e.WWWAuthenticate, want)
	}
}

func TestInsufficientScopeChallenge(t *testing.T) {
	e := gwerr.InsufficientScope([]string{"mcp:read"}, meta)
	if e.HTTPStatus != 403 || e.RPCCode != gwerr.RPCForbidden || e.Reason != gwerr.ReasonInsufficientScope {
		t.Fatalf("%+v", e)
	}
	want := `Bearer error="insufficient_scope", scope="mcp:read", resource_metadata="` + meta + `"`
	if e.WWWAuthenticate != want {
		t.Fatalf("got %q want %q", e.WWWAuthenticate, want)
	}
	got, _ := e.Data["required_scopes"].([]string)
	if len(got) != 1 || got[0] != "mcp:read" {
		t.Fatalf("%v", e.Data)
	}
}

func TestPolicyUnavailable(t *testing.T) {
	e := gwerr.PolicyUnavailable(nil)
	if e.HTTPStatus != 503 || e.RPCCode != gwerr.RPCInternal || e.Reason != gwerr.ReasonPolicyUnavailable || !e.Retryable {
		t.Fatalf("%+v", e)
	}
	if e.Cause != nil {
		t.Fatal(e.Cause)
	}
}

func TestChallengeQuotesSpecialCharacters(t *testing.T) {
	e := gwerr.InvalidToken(`say "hi"\n`, `http://example.com/a"b`)
	if !strings.Contains(e.WWWAuthenticate, `error_description="say \"hi\"\\n"`) {
		t.Fatal(e.WWWAuthenticate)
	}
	if !strings.Contains(e.WWWAuthenticate, `resource_metadata="http://example.com/a\"b"`) {
		t.Fatal(e.WWWAuthenticate)
	}
}

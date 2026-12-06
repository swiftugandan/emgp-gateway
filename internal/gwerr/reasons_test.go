package gwerr_test

import (
	"errors"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

func TestCoreConstructors(t *testing.T) {
	cases := []*gwerr.Error{
		gwerr.InvalidRequest("", ""),
		gwerr.UpstreamUnavailable(errors.New("x")),
		gwerr.UpstreamTimeout(errors.New("x")),
		gwerr.UpstreamResponseTooLarge(),
		gwerr.Internal(nil),
		gwerr.MissingToken("http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp"),
		gwerr.InvalidToken("token is expired", "http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp"),
		gwerr.InsufficientScope([]string{"mcp:read"}, "http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp"),
	}
	for _, e := range cases {
		if e.Reason == "" || e.Error() == "" || e.DocsURL() == "" {
			t.Fatalf("%+v", e)
		}
	}
	_, ok := gwerr.As(nil)
	if ok {
		t.Fatal("nil")
	}
	if (*gwerr.Error)(nil).Error() != "" {
		t.Fatal("nil error string")
	}
	if (*gwerr.Error)(nil).Unwrap() != nil || (*gwerr.Error)(nil).DocsURL() == "" {
		t.Fatal("nil unwrap/docs")
	}
	e := gwerr.ParseError(errors.New("x"))
	if e.Unwrap() == nil {
		t.Fatal("cause")
	}
}

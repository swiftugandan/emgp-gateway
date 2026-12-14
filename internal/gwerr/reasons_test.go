package gwerr_test

import (
	"errors"
	"strings"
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
		gwerr.PolicyUnavailable(errors.New("no policy")),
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

func TestProtocolConstructors(t *testing.T) {
	missing := gwerr.HeaderMissing(gwerr.HeaderMethod, "tools/list")
	if missing.RPCCode != gwerr.RPCHeaderMismatch || missing.Reason != gwerr.ReasonHeaderMissing {
		t.Fatalf("%+v", missing)
	}
	if missing.Data["header"] != gwerr.HeaderMethod || missing.Data["expected"] != "tools/list" || missing.Data["received"] != "" {
		t.Fatalf("%+v", missing.Data)
	}
	mismatch := gwerr.HeaderMismatch(gwerr.HeaderProtocolVersion, "2026-07-28", "2025-11-25")
	if mismatch.Reason != gwerr.ReasonHeaderMismatch || mismatch.RPCCode != -32020 {
		t.Fatalf("%+v", mismatch)
	}
	name := gwerr.HeaderNameMismatch("uri", "file://a", "file://b")
	if name.Data["header"] != gwerr.HeaderName || !strings.Contains(name.Message, "params.uri") {
		t.Fatalf("%+v", name)
	}
	unsup := gwerr.UnsupportedProtocolVersion("2099-01-01", []string{"2026-07-28"})
	if unsup.RPCCode != gwerr.RPCUnsupportedProtocolVersion || unsup.Data["requested"] != "2099-01-01" {
		t.Fatalf("%+v", unsup)
	}
	supported, ok := unsup.Data["supported"].([]string)
	if !ok || len(supported) == 0 {
		t.Fatalf("supported %v", unsup.Data["supported"])
	}
	batch := gwerr.BatchNotSupported()
	if batch.RPCCode != gwerr.RPCInvalidRequest || batch.Reason != gwerr.ReasonBatchNotSupported {
		t.Fatalf("%+v", batch)
	}
}

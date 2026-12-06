package gwerr_test

import (
	"errors"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

func TestAsWrapsUnknown(t *testing.T) {
	ge := gwerr.Internal(errors.New("boom"))
	if ge.Reason != gwerr.ReasonInternalError || ge.RPCCode != gwerr.RPCInternal {
		t.Fatalf("%+v", ge)
	}
	if ge.Unwrap() == nil {
		t.Fatal("cause dropped")
	}
}

func TestAsIdentity(t *testing.T) {
	orig := gwerr.RequestTooLarge()
	got := gwerr.Internal(orig)
	if got != orig {
		t.Fatal("Internal remapped a gwerr.Error")
	}
	extracted, ok := gwerr.As(orig)
	if !ok || extracted.Reason != gwerr.ReasonRequestTooLarge {
		t.Fatal(extracted, ok)
	}
}

func TestDocsURL(t *testing.T) {
	e := gwerr.ParseError(nil)
	if e.DocsURL() != gwerr.DocsBase+"parse_error" {
		t.Fatal(e.DocsURL())
	}
}

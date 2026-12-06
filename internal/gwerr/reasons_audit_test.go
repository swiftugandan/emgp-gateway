package gwerr_test

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

func TestAuditUnavailable(t *testing.T) {
	e := gwerr.AuditUnavailable()
	if e.HTTPStatus != 503 || e.RPCCode != gwerr.RPCInternal || e.Reason != gwerr.ReasonAuditUnavailable {
		t.Fatalf("%+v", e)
	}
	if !e.Retryable || e.Hint == "" || e.Message == "" {
		t.Fatalf("%+v", e)
	}
	if e.DocsURL() == "" || e.Error() == "" {
		t.Fatal(e)
	}
}

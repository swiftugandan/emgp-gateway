package pipeline

import (
	"errors"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

func TestUnexportedHelpers(t *testing.T) {
	if (AuthenticateStage{}).Name() != "authenticate" {
		t.Fatal("authn name")
	}
	if (AuthorizeStage{}).Name() != "authorize" {
		t.Fatal("authz name")
	}
	se := stageError{stage: "x", err: errors.New("boom")}
	if se.Error() != "boom" {
		t.Fatal(se.Error())
	}
	if reasonOf(errors.New("x")) != string(gwerr.ReasonInternalError) {
		t.Fatal(reasonOf(errors.New("x")))
	}
	if reasonOf(se) != string(gwerr.ReasonInternalError) {
		t.Fatal("stage reason")
	}
	if phaseLabel(PhaseAuthenticate) != "authenticate" || phaseLabel(PhaseTransport) != "transport" || phaseLabel(PhaseAuthorize) != "authorize" || phaseLabel(PhaseExtensions) != "extensions" || phaseLabel(1) != "pipeline" {
		t.Fatal("labels")
	}
	if truncate("abcdef", 3) != "abc" {
		t.Fatal(truncate("abcdef", 3))
	}
	ex := &Exchange{}
	if _, ok := ex.Get("missing"); ok {
		t.Fatal("get")
	}
	if rpcIDString(nil) != "" {
		t.Fatal("empty id")
	}
	if string(extractID([]byte("not-json"))) != "null" {
		t.Fatal(extractID([]byte("not-json")))
	}
}

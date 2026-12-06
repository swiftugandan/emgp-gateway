package pipeline

import (
	"errors"
	"strings"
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

func TestRPCIDFromPrefix(t *testing.T) {
	truncated := []byte(`{"id":"core-06-too-large","params":{"value":"` + strings.Repeat("x", 40))
	if string(rpcIDFromPrefix(truncated)) != `"core-06-too-large"` {
		t.Fatalf("truncated %s", rpcIDFromPrefix(truncated))
	}
	later := []byte(`{"jsonrpc":"2.0","id":"abc","params":{"v":"`)
	if string(rpcIDFromPrefix(later)) != `"abc"` {
		t.Fatalf("later %s", rpcIDFromPrefix(later))
	}
	if string(rpcIDFromPrefix([]byte(`{"id":7}`))) != "7" {
		t.Fatal("numeric")
	}
	for _, b := range []string{
		`not-json`,
		`[1,2]`,
		`{`,
		`{}`,
		`{"":1}`,
		`{"id":`,
		`{"id":null}`,
		`{"params":{"value":"`,
	} {
		if rpcIDFromPrefix([]byte(b)) != nil {
			t.Fatalf("%q yielded %s", b, rpcIDFromPrefix([]byte(b)))
		}
	}
}

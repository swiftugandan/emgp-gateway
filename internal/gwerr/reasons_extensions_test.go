package gwerr_test

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

func TestExtensionConstructors(t *testing.T) {
	cases := []struct {
		name   string
		err    *gwerr.Error
		status int
		code   int
		reason gwerr.Reason
	}{
		{"task_not_owned", gwerr.TaskNotOwned(), 403, gwerr.RPCForbidden, gwerr.ReasonTaskNotOwned},
		{"cursor_not_owned", gwerr.CursorNotOwned(), 403, gwerr.RPCForbidden, gwerr.ReasonCursorNotOwned},
		{"invalid_cursor", gwerr.InvalidCursor(), 400, gwerr.RPCInvalidParams, gwerr.ReasonInvalidCursor},
		{"unsafe_resource_uri", gwerr.UnsafeResourceURI(), 400, gwerr.RPCInvalidParams, gwerr.ReasonUnsafeResourceURI},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err.HTTPStatus != tc.status || tc.err.RPCCode != tc.code || tc.err.Reason != tc.reason {
				t.Fatalf("%+v", tc.err)
			}
			if tc.err.Retryable || tc.err.Message == "" || tc.err.Hint == "" {
				t.Fatalf("message/hint/retryable: %+v", tc.err)
			}
			if tc.err.DocsURL() != gwerr.DocsBase+string(tc.reason) {
				t.Fatalf("docs %s", tc.err.DocsURL())
			}
		})
	}
}

func TestTaskNotOwnedIdenticalForOracle(t *testing.T) {
	a := gwerr.TaskNotOwned()
	b := gwerr.TaskNotOwned()
	if a.Message != b.Message || a.Reason != b.Reason || a.HTTPStatus != b.HTTPStatus || a.RPCCode != b.RPCCode {
		t.Fatal("task_not_owned must be identical for unknown and foreign tasks")
	}
}

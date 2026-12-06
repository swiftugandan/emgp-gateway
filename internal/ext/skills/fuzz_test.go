package skills

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

func FuzzCheckResourceURI(f *testing.F) {
	f.Add("skill://operations/refunds/SKILL.md")
	f.Add("skill://operations/refunds/../../../../etc/passwd")
	f.Add("skill://operations/refunds/%2e%2e/%2e%2e/etc/passwd")
	f.Add("ui://emgp-fixture/dashboard")
	f.Add("skill://x/%2fetc/passwd")
	f.Add("skill://x/%5cwindows")
	f.Add("skill://x/\x00")
	f.Add("")
	f.Add("http://example.com/a/b")
	f.Fuzz(func(t *testing.T, uri string) {
		err := CheckResourceURI(uri)
		if err == nil {
			return
		}
		ge, ok := gwerr.As(err)
		if !ok || ge.Reason != gwerr.ReasonUnsafeResourceURI {
			t.Fatalf("unexpected error for %q: %v", uri, err)
		}
	})
}

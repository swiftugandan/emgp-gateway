package skills

import "testing"

func TestURIGuardStub(t *testing.T) {
	if err := CheckResourceURI("skill://x/../etc/passwd"); err != nil {
		t.Fatal(err)
	}
	if NewURIGuard().Name() == "" {
		t.Fatal("name")
	}
}

package version_test

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/version"
)

func TestVersionDefaults(t *testing.T) {
	if version.Version == "" {
		t.Fatal("Version")
	}
}

package upstreamcred

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestNew(t *testing.T) {
	for _, typ := range []string{"", "none", "static", "oauth_client_credentials"} {
		src, err := New(config.Credential{Type: typ})
		if err != nil || src == nil || src.Name() != "none" {
			t.Fatalf("%s: %v %v", typ, src, err)
		}
	}
	if _, err := New(config.Credential{Type: "nope"}); err == nil {
		t.Fatal("expected error")
	}
}

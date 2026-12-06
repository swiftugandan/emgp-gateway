package config_test

import (
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestAcceptedAlgsRejectsPS256(t *testing.T) {
	raw := strings.Replace(validJSON(), `"accepted_algs": ["RS256", "ES256"]`, `"accepted_algs": ["PS256"]`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "accepted_algs") {
		t.Fatalf("got %v", err)
	}
}

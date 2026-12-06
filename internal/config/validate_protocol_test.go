package config_test

import (
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestProtocolVersionFormat(t *testing.T) {
	raw := strings.Replace(validJSON(), `"supported_versions": ["2026-07-28"]`, `"supported_versions": ["not-a-date"]`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "protocol.supported_versions[0]") {
		t.Fatalf("err=%v", err)
	}
	if !strings.Contains(err.Error(), "YYYY-MM-DD") {
		t.Fatalf("err=%v", err)
	}
}

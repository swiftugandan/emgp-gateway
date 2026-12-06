package config_test

import (
	"strings"
	"testing"
)

func TestValidateStateCursorKeysEnv(t *testing.T) {
	raw := strings.Replace(validJSON(), `"cursor_keys_env": "EMGP_CURSOR_KEYS"`, `"cursor_keys_env": "123BAD"`, 1)
	err := parseOrErr(t, raw)
	if err == nil || !strings.Contains(err.Error(), "cursor_keys_env") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateStateEventsDelivery(t *testing.T) {
	raw := strings.Replace(validJSON(), `"delivery": ["poll"]`, `"delivery": ["webhook"]`, 1)
	err := parseOrErr(t, raw)
	if err == nil || !strings.Contains(err.Error(), "delivery") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateStateAcceptsPollAndEnv(t *testing.T) {
	if err := parseOrErr(t, validJSON()); err != nil {
		t.Fatal(err)
	}
}

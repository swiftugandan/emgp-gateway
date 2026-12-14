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

func TestRevocationRequiresCredentials(t *testing.T) {
	raw := strings.Replace(validJSON(), `"jwks_min_refresh": "30s"`,
		`"jwks_min_refresh": "30s", "revocation": {"introspection_url": "http://127.0.0.1:8092/as/introspect", "bound": "2s"}`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "auth.revocation.client_id") {
		t.Fatalf("got %v", err)
	}

	raw = strings.Replace(validJSON(), `"jwks_min_refresh": "30s"`,
		`"jwks_min_refresh": "30s", "revocation": {"introspection_url": "http://127.0.0.1:8092/as/introspect", "bound": "2s", "client_id": "emgp-resource-server-client", "client_secret_env": "EMGP_AUTH_CLIENT_SECRET"}`, 1)
	if _, err := config.Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestRevocationRejectsNonLoopbackHTTP(t *testing.T) {
	raw := strings.Replace(validJSON(), `"jwks_min_refresh": "30s"`,
		`"jwks_min_refresh": "30s", "revocation": {"introspection_url": "http://example.com/introspect", "client_id": "c", "client_secret_env": "S"}`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "auth.revocation.introspection_url") {
		t.Fatalf("got %v", err)
	}
}

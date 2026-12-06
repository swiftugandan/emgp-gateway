package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func validJSON() string {
	return `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9090"},
  "protocol": {"supported_versions": ["2026-07-28"], "allow_legacy_clients": false},
  "limits": {"max_request_bytes": 1048576, "max_response_bytes": 8388608, "upstream_timeout": "30s", "shutdown_grace": "20s"},
  "auth": {
    "mode": "jwt",
    "authorization_servers": [{"issuer": "http://127.0.0.1:8092/as", "jwks_uri": "http://127.0.0.1:8092/as/jwks.json"}],
    "accepted_algs": ["RS256", "ES256"],
    "require_typ": "at+jwt",
    "clock_skew": "60s",
    "jwks_min_refresh": "30s"
  },
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "scopes_supported": ["mcp:read", "mcp:write"],
    "upstream": {
      "url": "http://127.0.0.1:8091/mcp",
      "credential": {"type": "static", "header": "Authorization", "value_env": "EMGP_UPSTREAM_TOKEN", "prefix": "Bearer "}
    },
    "policy": {"default_scopes": ["mcp:read"], "tools": {"protected_action": {"scopes": ["mcp:read"]}}},
    "extensions": {"tasks": {"enabled": true}, "skills": {"enabled": true}, "ui": {"enabled": true}, "events": {"enabled": true, "delivery": ["poll"]}}
  }],
  "state": {"tasks": {"store": "memory", "max_ttl": "24h"}, "events": {"cursor_keys_env": "EMGP_CURSOR_KEYS", "cursor_ttl": "24h"}},
  "audit": {"sink": "stdout", "path": "", "on_failure": "fail_closed", "redact_subject": false},
  "telemetry": {"metrics": true, "tracing": "w3c"},
  "log": {"level": "info", "format": "json"}
}`
}

func TestParseValid(t *testing.T) {
	cfg, err := config.Parse([]byte(validJSON()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Servers[0].ID != "fixture" {
		t.Fatal(cfg.Servers[0].ID)
	}
	if d := cfg.Digest(); len(d) != 64 {
		t.Fatalf("digest %q", d)
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	_, err := config.Parse([]byte(`{"version":1,"listen":{"addr":"127.0.0.1:8080"},"nope":true}`))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("err=%v", err)
	}
}

func TestInlineSecretRejected(t *testing.T) {
	raw := strings.Replace(validJSON(), `"value_env": "EMGP_UPSTREAM_TOKEN"`, `"value": "super-secret"`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil {
		t.Fatal("expected inline secret to fail")
	}
	var fe config.FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("%T %v", err, err)
	}
	joined := fe.Error()
	if !strings.Contains(joined, "servers[0].upstream.credential.value") || !strings.Contains(joined, "hint:") {
		t.Fatalf("missing path/hint: %s", joined)
	}
}

func TestResourceMustBePublicURL(t *testing.T) {
	raw := strings.Replace(validJSON(), `"resource": "http://127.0.0.1:8080/mcp"`, `"resource": "http://example.com/mcp"`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "servers[0].resource") {
		t.Fatalf("err=%v", err)
	}
	if !strings.Contains(err.Error(), "public URL clients use") {
		t.Fatalf("hint missing: %v", err)
	}
}

func TestNonLoopbackAdminNeedsTLS(t *testing.T) {
	raw := strings.Replace(validJSON(), `"admin": {"addr": "127.0.0.1:9090"}`, `"admin": {"addr": "0.0.0.0:9090"}`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "admin.token_env") {
		t.Fatalf("err=%v", err)
	}
}

func TestDigestIgnoresInlineValue(t *testing.T) {
	cfg, err := config.Parse([]byte(validJSON()))
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Digest()
	cfg.Servers[0].Upstream.Credential.Value = "should-not-matter"
	b := cfg.Digest()
	if a != b {
		t.Fatal("digest included secret value")
	}
}

func TestSnapshotReloadKeepsLastGood(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(good, []byte(validJSON()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(good)
	if err != nil {
		t.Fatal(err)
	}
	snap := config.NewSnapshot(cfg)
	if _, err := snap.Reload(bad); err == nil {
		t.Fatal("expected bad reload to fail")
	}
	if snap.Load() != cfg {
		t.Fatal("last known good was replaced")
	}
	if _, err := snap.Reload(good); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gw.json")
	if err := os.WriteFile(path, []byte(validJSON()), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen.Addr != "127.0.0.1:8080" {
		t.Fatal(cfg.Listen.Addr)
	}
}

func TestValidateCollectsAllErrors(t *testing.T) {
	cfg := &config.Config{Version: 2}
	cfg.ApplyDefaults()
	err := cfg.Validate()
	var fe config.FieldErrors
	if !errors.As(err, &fe) || len(fe) < 2 {
		t.Fatalf("want many errors, got %v", err)
	}
}

func FuzzLoadConfig(f *testing.F) {
	f.Add([]byte(validJSON()))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"version":1,"extra":true}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = config.Parse(b)
	})
}

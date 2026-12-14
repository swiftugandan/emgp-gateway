package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestPolicyFileMustBeAbsoluteAndReadable(t *testing.T) {
	raw := strings.Replace(validJSON(), `"policy": {"default_scopes": ["mcp:read"]`, `"policy": {"file": "relative.json", "default_scopes": ["mcp:read"]`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "servers[0].policy.file") || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative: %v", err)
	}

	raw = strings.Replace(validJSON(), `"policy": {"default_scopes": ["mcp:read"]`, `"policy": {"file": "/no/such/emgp-policy.json", "default_scopes": ["mcp:read"]`, 1)
	_, err = config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "cannot read policy file") {
		t.Fatalf("missing: %v", err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "policy.json")
	if err := os.WriteFile(path, []byte(`{"default_scopes":["mcp:read"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	raw = strings.Replace(validJSON(), `"policy": {"default_scopes": ["mcp:read"], "tools": {"protected_action": {"scopes": ["mcp:read"]}}}`,
		`"policy": {"file": "`+path+`", "default_scopes": ["mcp:read"], "tools": {"protected_action": {"scopes": ["mcp:read"]}}}`, 1)
	if _, err := config.Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "not valid policy JSON") {
		t.Fatalf("invalid: %v", err)
	}

	huge, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := huge.Truncate(config.PolicyFileMaxBytes + 2); err != nil {
		t.Fatal(err)
	}
	if err := huge.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = config.Parse([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "exceeds 1 MiB") {
		t.Fatalf("too large: %v", err)
	}
}

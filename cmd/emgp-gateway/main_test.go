package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCfg(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gw.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateOKAndHelp(t *testing.T) {
	if code := run([]string{"validate", "-h"}); code != 0 {
		t.Fatalf("help %d", code)
	}
	if code := run([]string{"version"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"-h"}); code != 2 {
		t.Fatalf("usage %d", code)
	}
	if code := run(nil); code != 2 {
		t.Fatal(code)
	}
	if code := run([]string{"nope"}); code != 2 {
		t.Fatal(code)
	}
	if code := run([]string{"doctor", "-h"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"doctor"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"keys", "gen"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"keys"}); code != 2 {
		t.Fatal(code)
	}
	if code := run([]string{"keys", "-h"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"keys", "bogus"}); code != 2 {
		t.Fatal(code)
	}
	if code := run([]string{"serve", "-h"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"serve"}); code != 2 {
		t.Fatal(code)
	}
	if code := run([]string{"status", "-h"}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"validate"}); code != 2 {
		t.Fatal(code)
	}
}

func TestStatusAndValidateOK(t *testing.T) {
	p := writeCfg(t, `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9090"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://127.0.0.1:8091/mcp", "credential": {"type": "none"}}
  }]
}`)
	if code := run([]string{"validate", "-c", p}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"status", "-c", p}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"status", "--json", "-c", p}); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"validate", "-c=/no/such.json"}); code != 1 {
		t.Fatal(code)
	}
}

func TestValidatePrintsPathAndHint(t *testing.T) {
	p := writeCfg(t, `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9090"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "not-a-url",
    "upstream": {"url": "http://127.0.0.1:8091/mcp", "credential": {"type": "none"}}
  }]
}`)
	stderr := captureStderr(t, func() int { return run([]string{"validate", "-c", p}) })
	if !strings.Contains(stderr, "servers[0].resource") || !strings.Contains(stderr, "hint:") {
		t.Fatalf("stderr %q", stderr)
	}
}

func captureStderr(t *testing.T, fn func() int) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	code := fn()
	_ = w.Close()
	os.Stderr = old
	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	_ = r.Close()
	if code == 0 {
		t.Fatal("expected non-zero")
	}
	return string(buf[:n])
}

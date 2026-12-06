package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGatePassAndPending(t *testing.T) {
	dir := t.TempDir()
	rp := filepath.Join(dir, "report.json")
	reportJSON := `{
  "counts": {"pass": 2, "fail": 1, "error": 0, "skip": 1},
  "tests": [
    {"id": "CORE-02", "status": "PASS"},
    {"id": "CORE-04", "status": "PASS"},
    {"id": "CORE-01", "status": "FAIL", "message": "pending"},
    {"id": "CORE-07", "status": "SKIP"}
  ]
}`
	if err := os.WriteFile(rp, []byte(reportJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(cp, []byte(`[{"id":"CORE-07","automation":"planned"},{"id":"CORE-02","automation":"auto"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	led := filepath.Join(dir, "expect")
	if err := os.Mkdir(led, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(led, "f0.txt"), []byte("CORE-02\nCORE-04\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(led, "pending.txt"), []byte("CORE-01\tA\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"--report", rp, "--catalog", cp, "--expect", led}); code != 0 {
		t.Fatalf("code %d", code)
	}
	if code := run([]string{"--report", rp, "--catalog", cp, "--expect", led, "--only", "CORE-02"}); code != 0 {
		t.Fatalf("only %d", code)
	}
	if code := run([]string{"--report", rp, "--catalog", cp, "--expect", led, "--require-total", "99"}); code != 1 {
		t.Fatalf("require-total %d", code)
	}
	if code := run([]string{}); code != 2 {
		t.Fatalf("usage %d", code)
	}
	if nz("", "x") != "x" || nz("a", "x") != "a" {
		t.Fatal("nz")
	}
}

func TestGateUnexpectedFail(t *testing.T) {
	dir := t.TempDir()
	rp := filepath.Join(dir, "report.json")
	_ = os.WriteFile(rp, []byte(`{"tests":[{"id":"CORE-99","status":"FAIL","message":"boom"}]}`), 0o644)
	cp := filepath.Join(dir, "catalog.json")
	_ = os.WriteFile(cp, []byte(`[]`), 0o644)
	led := filepath.Join(dir, "expect")
	_ = os.Mkdir(led, 0o755)
	_ = os.WriteFile(filepath.Join(led, "f0.txt"), []byte("CORE-02\n"), 0o644)
	if code := run([]string{"--report", rp, "--catalog", cp, "--expect", led}); code != 1 {
		t.Fatalf("code %d", code)
	}
}

func TestGateMisconfiguredSkip(t *testing.T) {
	dir := t.TempDir()
	rp := filepath.Join(dir, "report.json")
	_ = os.WriteFile(rp, []byte(`{"tests":[{"id":"CORE-05","status":"SKIP"}]}`), 0o644)
	cp := filepath.Join(dir, "catalog.json")
	_ = os.WriteFile(cp, []byte(`[{"id":"CORE-05","automation":"auto"}]`), 0o644)
	led := filepath.Join(dir, "expect")
	_ = os.Mkdir(led, 0o755)
	if code := run([]string{"--report", rp, "--catalog", cp, "--expect", led}); code != 1 {
		t.Fatalf("code %d", code)
	}
}

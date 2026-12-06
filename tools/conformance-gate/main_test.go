package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadLedger(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f0.txt"), []byte("CORE-02\nCORE-04\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pending.txt"), []byte("CORE-01\tA\nCORE-02\tshould be dropped\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect, pending, err := loadLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !expect["CORE-02"] || pending["CORE-02"] != "" {
		t.Fatalf("CORE-02 should be expected not pending: %+v %+v", expect, pending)
	}
	if pending["CORE-01"] != "A" {
		t.Fatalf("pending CORE-01: %q", pending["CORE-01"])
	}
}

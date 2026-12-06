package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditGate(t *testing.T) {
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	good := `{"rpc_id":"core-06-too-large","outcome":"deny","reason":"request_too_large","upstream_called":false}`
	cases := []struct {
		name    string
		expect  string
		pending string
		lines   string
		omit    bool
		missing bool
		only    string
		want    int
	}{
		{name: "matching CORE-06", expect: "CORE-06\n", lines: good + "\n", want: 0},
		{name: "missing event", expect: "CORE-06\n", lines: `{"rpc_id":"other","outcome":"allow","upstream_called":false}` + "\n", want: 1},
		{name: "wrong reason", expect: "CORE-06\n", lines: `{"rpc_id":"core-06-too-large","outcome":"deny","reason":"header_mismatch","upstream_called":false}` + "\n", want: 1},
		{name: "upstream called", expect: "CORE-06\n", lines: `{"rpc_id":"core-06-too-large","outcome":"deny","reason":"request_too_large","upstream_called":true}` + "\n", want: 1},
		{name: "id not in ledger ignored", expect: "CORE-06\n", pending: "CORE-01\tA\n", lines: good + "\n" + `{"rpc_id":"core-01-unsupported","outcome":"deny","reason":"nope","upstream_called":true}` + "\n", want: 0},
		{name: "audit omitted is skip", expect: "CORE-06\n", lines: `{"rpc_id":"core-06-too-large","outcome":"deny","reason":"nope","upstream_called":true}` + "\n", omit: true, want: 0},
		{name: "missing file", expect: "CORE-06\n", missing: true, want: 1},
		{name: "duplicate deny", expect: "CORE-06\n", lines: good + "\n" + good + "\n", want: 1},
		{name: "only non-denial skips denial checks", expect: "CORE-02\nCORE-06\n", only: "CORE-02", want: 0},
		{name: "ledger addition activates the check", expect: "CORE-01\nCORE-06\n", lines: good + "\n", want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := gateArgs(t, tc.expect, tc.pending, tc.lines, tc.omit, tc.missing)
			if tc.only != "" {
				args = append(args, "--only", tc.only)
			}
			if code := run(args); code != tc.want {
				t.Fatalf("code %d, want %d", code, tc.want)
			}
		})
	}
}

func TestCurrentLedgerActiveDenials(t *testing.T) {
	expect, pending, err := loadLedger("../../conformance/expect.d")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range denialChecks {
		if expect[d.id] {
			got = append(got, d.id)
		}
		if pending[d.id] != "" && expect[d.id] {
			t.Fatalf("%s is both pending and expected", d.id)
		}
	}
	want := "CORE-01,CORE-05,CORE-06,CORE-13,CORE-14,CORE-15,CORE-16,CORE-17,CORE-18,AUTHZ-01,AUTHN-02,AUTHN-03,AUTHN-04,AUTHN-05,AUTHN-06,AUTHN-07,AUTHZ-EMA-03,TASK-02,EVENT-02,SKILL-02"
	if strings.Join(got, ",") != want {
		t.Fatalf("active denials %v, want %s", got, want)
	}
}

func TestAuditJWTLeakDoesNotEchoToken(t *testing.T) {
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	token := "eyJ" + strings.Repeat("a", 8) + "." + strings.Repeat("b", 8) + "." + strings.Repeat("c", 8)
	lines := `{"rpc_id":"core-06-too-large","outcome":"deny","reason":"request_too_large","upstream_called":false,"subject":"` + token + `"}` + "\n"
	args := gateArgs(t, "CORE-06\n", "", lines, false, false)
	code, stdout, stderr := captureRun(t, args)
	if code != 1 {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(stdout, "JWT-shaped string") {
		t.Fatalf("stdout missing JWT finding:\n%s", stdout)
	}
	if strings.Contains(stdout, token) || strings.Contains(stderr, token) {
		t.Fatal("gate echoed a JWT-shaped string")
	}
}

func gateArgs(t *testing.T, expect, pending, lines string, omit, missing bool) []string {
	t.Helper()
	dir := t.TempDir()
	ids := ledgerIDs(expect)
	var tests []string
	for _, id := range ids {
		tests = append(tests, fmt.Sprintf(`{"id":%q,"status":"PASS"}`, id))
	}
	report := fmt.Sprintf(`{"counts":{"pass":%d,"fail":0,"error":0,"skip":0},"tests":[%s]}`, len(tests), strings.Join(tests, ","))
	reportPath := filepath.Join(dir, "report.json")
	catalogPath := filepath.Join(dir, "catalog.json")
	if err := os.WriteFile(reportPath, []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, []byte(`[]`), 0o644); err != nil {
		t.Fatal(err)
	}
	led := filepath.Join(dir, "expect")
	if err := os.Mkdir(led, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(led, "f0.txt"), []byte(expect), 0o644); err != nil {
		t.Fatal(err)
	}
	if pending != "" {
		if err := os.WriteFile(filepath.Join(led, "pending.txt"), []byte(pending), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--report", reportPath, "--catalog", catalogPath, "--expect", led}
	if omit {
		return args
	}
	auditPath := filepath.Join(dir, "audit.jsonl")
	if !missing {
		if err := os.WriteFile(auditPath, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return append(args, "--audit", auditPath)
}

func ledgerIDs(expect string) []string {
	var ids []string
	for _, line := range strings.Split(expect, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ids = append(ids, strings.Fields(line)[0])
	}
	return ids
}

func captureRun(t *testing.T, args []string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	or, ow, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	er, ew, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = ow, ew
	outC := make(chan string, 1)
	errC := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(or)
		outC <- string(b)
	}()
	go func() {
		b, _ := io.ReadAll(er)
		errC <- string(b)
	}()
	code := run(args)
	_ = ow.Close()
	_ = ew.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	return code, <-outC, <-errC
}

func TestWriteGitHubStepSummaryStaysInWorkspace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GITHUB_WORKSPACE", root)
	t.Setenv("RUNNER_TEMP", "")
	inside := filepath.Join(root, "summary.md")
	if err := writeGitHubStepSummary(inside, "ok"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(inside)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "ok" {
		t.Fatalf("got %q", b)
	}
	outside := filepath.Join(t.TempDir(), "escape.md")
	if err := writeGitHubStepSummary(outside, "nope"); err == nil {
		t.Fatal("expected path outside workspace to fail")
	}
}

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type catalogEntry struct {
	ID         string `json:"id"`
	Automation string `json:"automation"`
	Title      string `json:"title"`
}

type report struct {
	Counts struct {
		Pass  int `json:"pass"`
		Fail  int `json:"fail"`
		Error int `json:"error"`
		Skip  int `json:"skip"`
	} `json:"counts"`
	Tests []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Title   string `json:"title"`
	} `json:"tests"`
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("conformance-gate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	reportPath := fs.String("report", "", "emgp-report.json")
	catalogPath := fs.String("catalog", "", "output of emgp-conformance list --json")
	expectDir := fs.String("expect", "conformance/expect.d", "directory of expected PASS ids and pending.txt")
	requireTotal := fs.Int("require-total", 0, "if >0, require this many PASS results")
	only := fs.String("only", "", "if set, only check this test id")
	auditPath := fs.String("audit", "", "JSONL audit file; when set, each denial id in the ledger must have exactly one deny event")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *reportPath == "" || *catalogPath == "" {
		fmt.Fprintln(os.Stderr, "conformance-gate: --report and --catalog are required")
		return 2
	}
	rep, err := loadReport(*reportPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	catalog, err := loadCatalog(*catalogPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	expect, pending, err := loadLedger(*expectDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if *only != "" {
		filtered := map[string]bool{}
		if expect[*only] {
			filtered[*only] = true
		}
		expect = filtered
	}

	byID := map[string]string{}
	msg := map[string]string{}
	for _, t := range rep.Tests {
		byID[t.ID] = strings.ToUpper(t.Status)
		msg[t.ID] = t.Message
	}
	auto := map[string]string{}
	for _, c := range catalog {
		auto[c.ID] = c.Automation
	}

	var problems []string
	var expectedPass, pendingIDs, plannedSkip []string

	for id := range expect {
		st := byID[id]
		if st != "PASS" {
			problems = append(problems, fmt.Sprintf("%s: expected PASS, got %s (%s)", id, nz(st, "missing"), msg[id]))
			continue
		}
		expectedPass = append(expectedPass, id)
	}
	for id := range pending {
		pendingIDs = append(pendingIDs, id)
	}
	sort.Strings(expectedPass)
	sort.Strings(pendingIDs)

	for _, t := range rep.Tests {
		id, st := t.ID, strings.ToUpper(t.Status)
		if expect[id] {
			continue
		}
		if _, ok := pending[id]; ok {
			continue
		}
		if st == "SKIP" && auto[id] == "planned" {
			plannedSkip = append(plannedSkip, id)
			continue
		}
		if st == "FAIL" || st == "ERROR" {
			problems = append(problems, fmt.Sprintf("%s: %s is not pending (%s)", id, st, t.Message))
			continue
		}
		if st == "SKIP" && auto[id] != "planned" {
			problems = append(problems, fmt.Sprintf("%s: SKIP but automation=%s (harness misconfigured?)", id, auto[id]))
		}
	}
	sort.Strings(plannedSkip)

	if *requireTotal > 0 && rep.Counts.Pass != *requireTotal {
		problems = append(problems, fmt.Sprintf("PASS count %d != --require-total %d", rep.Counts.Pass, *requireTotal))
	}

	auditNote := ""
	if *auditPath != "" {
		note, probs := checkAudit(*auditPath, expect)
		auditNote = note
		problems = append(problems, probs...)
	}

	summary := render(expectedPass, pendingIDs, pending, byID, plannedSkip, problems, rep, auditNote)
	fmt.Print(summary)
	if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
		_ = writeGitHubStepSummary(p, summary)
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

func render(expectedPass, pendingIDs []string, pending map[string]string, byID map[string]string, plannedSkip, problems []string, rep report, auditNote string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# EMGP conformance gate\n\n")
	fmt.Fprintf(&b, "Runner counts: pass=%d fail=%d error=%d skip=%d\n\n", rep.Counts.Pass, rep.Counts.Fail, rep.Counts.Error, rep.Counts.Skip)
	fmt.Fprintf(&b, "Ledger: **%d PASS** (expected), **%d pending**, **%d planned SKIP**.\n\n", len(expectedPass), len(pendingIDs), len(plannedSkip))
	fmt.Fprintf(&b, "This project passes the runnable tests listed in `conformance/expect.d`. It is not a certification.\n\n")
	fmt.Fprintf(&b, "## Expected PASS\n\n")
	for _, id := range expectedPass {
		fmt.Fprintf(&b, "- `%s` PASS\n", id)
	}
	fmt.Fprintf(&b, "\n## Pending\n\n")
	for _, id := range pendingIDs {
		st := byID[id]
		if st == "" {
			st = "missing"
		}
		fmt.Fprintf(&b, "- `%s` %s (%s)\n", id, st, pending[id])
	}
	fmt.Fprintf(&b, "\n## Planned SKIP\n\n")
	for _, id := range plannedSkip {
		fmt.Fprintf(&b, "- `%s`\n", id)
	}
	if auditNote != "" {
		fmt.Fprintf(&b, "\n## Audit\n\n%s", auditNote)
	}
	if len(problems) > 0 {
		fmt.Fprintf(&b, "\n## Problems\n\n")
		for _, p := range problems {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}
	return b.String()
}

func loadReport(path string) (report, error) {
	var r report
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(b, &r)
	return r, err
}

func loadCatalog(path string) ([]catalogEntry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c []catalogEntry
	err = json.Unmarshal(b, &c)
	return c, err
}

func loadLedger(dir string) (expect map[string]bool, pending map[string]string, err error) {
	expect = map[string]bool{}
	pending = map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, err
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			id, rest, _ := strings.Cut(line, "\t")
			id = strings.Fields(id)[0]
			if e.Name() == "pending.txt" {
				pending[id] = strings.TrimSpace(rest)
			} else {
				expect[id] = true
			}
		}
		_ = f.Close()
		if err := sc.Err(); err != nil {
			return nil, nil, err
		}
	}
	for id := range expect {
		delete(pending, id)
	}
	return expect, pending, nil
}

func nz(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// writeGitHubStepSummary writes summary to GITHUB_STEP_SUMMARY after checking
// the path stays under GITHUB_WORKSPACE or RUNNER_TEMP.
func writeGitHubStepSummary(raw, summary string) error {
	target, err := filepath.Abs(filepath.Clean(raw))
	if err != nil {
		return err
	}
	if !underRunnerDir(target) {
		return fmt.Errorf("GITHUB_STEP_SUMMARY is outside the runner workspace")
	}
	// Rel against the filesystem root so WriteFile sees a path that is not getenv-tainted (gosec G703).
	rel, err := filepath.Rel(string(filepath.Separator), target)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("GITHUB_STEP_SUMMARY is not a local path")
	}
	return os.WriteFile(filepath.Join(string(filepath.Separator), rel), []byte(summary), 0o600)
}

func underRunnerDir(target string) bool {
	for _, rootEnv := range []string{"GITHUB_WORKSPACE", "RUNNER_TEMP"} {
		root := os.Getenv(rootEnv)
		if root == "" {
			continue
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(absRoot, target)
		if err != nil {
			continue
		}
		if rel == "." || filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

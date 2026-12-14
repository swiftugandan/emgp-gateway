package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

type checkResult struct {
	Verdict string
	Name    string
	Detail  string
	Hint    string
}

type checkReport struct {
	checks []checkResult
}

func (r *checkReport) pass(name, detail string) {
	r.checks = append(r.checks, checkResult{Verdict: "PASS", Name: name, Detail: detail})
}

func (r *checkReport) fail(name, detail, hint string) {
	r.checks = append(r.checks, checkResult{Verdict: "FAIL", Name: name, Detail: detail, Hint: hint})
}

func (r *checkReport) skip(name, detail, hint string) {
	r.checks = append(r.checks, checkResult{Verdict: "SKIP", Name: name, Detail: detail, Hint: hint})
}

func (r *checkReport) failed() bool {
	for _, c := range r.checks {
		if c.Verdict == "FAIL" {
			return true
		}
	}
	return false
}

func cmdDoctor(args []string) int {
	path, rest, err := configPath(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if len(rest) == 1 && (rest[0] == "-h" || rest[0] == "--help") {
		fmt.Println(`Usage: emgp-gateway doctor -c FILE
Run local checks and print PASS, FAIL or SKIP for each.
Checks: config load, listen/admin addresses, admin token/TLS
when admin is not loopback, upstream TCP (never an MCP POST),
admin /healthz and /readyz when the admin listener is up, and
a writable audit.path when sink=file.
Exit 1 if any check fails. Colour is used only when stdout is a TTY.

Example: emgp-gateway doctor -c gateway.json`)
		return 0
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "doctor needs -c FILE")
		return 2
	}
	rep := runDoctor(path)
	writeDoctor(os.Stdout, writerColor(os.Stdout), path, rep)
	if rep.failed() {
		return 1
	}
	return 0
}

func runDoctor(path string) *checkReport {
	rep := &checkReport{}
	cfg, err := config.Load(path)
	if err != nil {
		rep.fail("config.load", oneLine(err.Error()), "Fix the file with emgp-gateway validate -c FILE.")
		rep.skip("listen.addr", "skipped because config did not load", "")
		rep.skip("admin.addr", "skipped because config did not load", "")
		rep.skip("admin.auth", "skipped because config did not load", "")
		rep.skip("upstream", "skipped because config did not load", "")
		rep.skip("admin.healthz", "skipped because config did not load", "")
		rep.skip("admin.readyz", "skipped because config did not load", "")
		rep.skip("audit.sink", "skipped because config did not load", "")
		return rep
	}
	rep.pass("config.load", fmt.Sprintf("loaded %s (digest=%s)", path, cfg.Digest()))
	checkListen(rep, cfg)
	checkAdminAddr(rep, cfg)
	checkAdminAuth(rep, cfg)
	checkUpstreams(rep, cfg)
	checkAdminHTTP(rep, cfg)
	checkAudit(rep, cfg)
	return rep
}

func checkListen(rep *checkReport, cfg *config.Config) {
	kind := "non-loopback"
	if addrLoopback(cfg.Listen.Addr) {
		kind = "loopback"
	}
	rep.pass("listen.addr", cfg.Listen.Addr+" ("+kind+")")
}

func checkAdminAddr(rep *checkReport, cfg *config.Config) {
	kind := "non-loopback"
	if addrLoopback(cfg.Admin.Addr) {
		kind = "loopback"
	}
	rep.pass("admin.addr", cfg.Admin.Addr+" ("+kind+")")
}

func checkAdminAuth(rep *checkReport, cfg *config.Config) {
	if addrLoopback(cfg.Admin.Addr) {
		rep.pass("admin.auth", "loopback; token and TLS not required")
		return
	}
	var missing []string
	if cfg.Admin.TokenEnv == "" {
		missing = append(missing, "admin.token_env is empty")
	} else if os.Getenv(cfg.Admin.TokenEnv) == "" {
		missing = append(missing, "environment variable "+cfg.Admin.TokenEnv+" is empty")
	}
	if cfg.Admin.TLSCertFile == "" || cfg.Admin.TLSKeyFile == "" {
		missing = append(missing, "TLS cert/key paths are empty")
	} else {
		if err := readableConfigFile(cfg.Admin.TLSCertFile); err != nil {
			missing = append(missing, "TLS cert not readable")
		}
		if err := readableConfigFile(cfg.Admin.TLSKeyFile); err != nil {
			missing = append(missing, "TLS key not readable")
		}
	}
	if len(missing) > 0 {
		rep.fail("admin.auth", strings.Join(missing, "; "),
			"Non-loopback admin needs a bearer from admin.token_env and TLS files. Bind 127.0.0.1 to skip.")
		return
	}
	rep.pass("admin.auth", "non-loopback; "+cfg.Admin.TokenEnv+" is set and TLS files exist")
}

func checkUpstreams(rep *checkReport, cfg *config.Config) {
	if len(cfg.Servers) == 0 {
		rep.fail("upstream", "no routes", "Add a servers[] entry with upstream.url.")
		return
	}
	for i, r := range cfg.Servers {
		name := "upstream." + r.ID
		if r.ID == "" {
			name = fmt.Sprintf("upstream[%d]", i)
		}
		if err := tcpDialURL(r.Upstream.URL, tcpCheckTimeout); err != nil {
			rep.fail(name, "tcp dial failed",
				fmt.Sprintf("Start the upstream or check servers[%d].upstream.url.", i))
			continue
		}
		rep.pass(name, "tcp reachable "+r.Upstream.URL)
	}
}

func checkAdminHTTP(rep *checkReport, cfg *config.Config) {
	if !addrLoopback(cfg.Admin.Addr) {
		rep.skip("admin.healthz", "HTTP probe is loopback-only",
			"Bind admin.addr to 127.0.0.1 to probe /healthz.")
		rep.skip("admin.readyz", "HTTP probe is loopback-only",
			"Bind admin.addr to 127.0.0.1 to probe /readyz.")
		return
	}
	if err := tcpDial(cfg.Admin.Addr, tcpCheckTimeout); err != nil {
		rep.skip("admin.healthz", "admin listener is not reachable",
			"Run emgp-gateway serve -c FILE, then re-run doctor.")
		rep.skip("admin.readyz", "admin listener is not reachable",
			"Run emgp-gateway serve -c FILE, then re-run doctor.")
		return
	}
	checkAdminPath(rep, cfg, "admin.healthz", "/healthz", http.StatusOK)
	checkAdminPath(rep, cfg, "admin.readyz", "/readyz", http.StatusOK)
}

func checkAdminPath(rep *checkReport, cfg *config.Config, name, path string, want int) {
	ctx, cancel := context.WithTimeout(context.Background(), adminHTTPTimeout)
	defer cancel()
	resp, err := adminGET(ctx, cfg, path)
	if err != nil {
		rep.fail(name, err.Error(), "Check admin.addr.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		hint := fmt.Sprintf("The admin listener answered HTTP %d.", resp.StatusCode)
		if path == "/readyz" {
			hint = "readyz is TCP-only; an upstream dial failed. Start the upstream or check servers[].upstream.url."
		}
		rep.fail(name, fmt.Sprintf("HTTP %d", resp.StatusCode), hint)
		return
	}
	rep.pass(name, fmt.Sprintf("HTTP %d", resp.StatusCode))
}

func checkAudit(rep *checkReport, cfg *config.Config) {
	if cfg.Audit.Sink != "file" {
		rep.pass("audit.sink", cfg.Audit.Sink+" (no file path to check)")
		return
	}
	if cfg.Audit.Path == "" {
		rep.fail("audit.sink", "audit.path is empty", "Set a writable JSONL path when audit.sink is file.")
		return
	}
	f, err := os.OpenFile(cfg.Audit.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: audit.path is operator configuration.
	if err != nil {
		rep.fail("audit.sink", "path is not writable",
			"Create the directory or pick a writable audit.path.")
		return
	}
	_ = f.Close()
	rep.pass("audit.sink", "file path is writable")
}

func writeDoctor(w io.Writer, color bool, path string, rep *checkReport) {
	fmt.Fprintf(w, "%s  %s\n", paint(color, ansiBold, "emgp-gateway doctor"), path)
	passed, failed, skipped := 0, 0, 0
	for _, c := range rep.checks {
		switch c.Verdict {
		case "PASS":
			passed++
		case "FAIL":
			failed++
		default:
			skipped++
		}
		writeCheck(w, color, c)
	}
	fmt.Fprintf(w, "%d passed, %d failed, %d skipped\n", passed, failed, skipped)
}

func writeCheck(w io.Writer, color bool, c checkResult) {
	label := c.Verdict
	switch c.Verdict {
	case "PASS":
		label = paint(color, ansiGreen, "PASS")
	case "FAIL":
		label = paint(color, ansiRed, "FAIL")
	case "SKIP":
		label = paint(color, ansiYellow, "SKIP")
	}
	fmt.Fprintf(w, "%s  %-18s %s\n", label, c.Name, c.Detail)
	if c.Hint != "" {
		fmt.Fprintf(w, "      hint: %s\n", c.Hint)
	}
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", "; ")
	return strings.TrimSpace(s)
}

func readableConfigFile(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	cleaned := filepath.Clean(p)
	var target string
	if filepath.IsAbs(cleaned) {
		rel, err := filepath.Rel(string(filepath.Separator), cleaned)
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("invalid path")
		}
		target = filepath.Join(string(filepath.Separator), rel)
	} else {
		if !filepath.IsLocal(cleaned) {
			return fmt.Errorf("path must be local")
		}
		abs, err := filepath.Abs(cleaned)
		if err != nil {
			return err
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(cwd, abs)
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("path escapes working directory")
		}
		target = rel
	}
	fi, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("not a regular file")
	}
	return nil
}

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func minimalCfgJSON() string {
	return `{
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
}`
}

func captureOut(t *testing.T, fn func() int) (stdout, stderr string, code int) {
	t.Helper()
	rout, wout, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rerr, werr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = wout, werr
	var outBuf, errBuf bytes.Buffer
	outDone := make(chan struct{})
	errDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(&outBuf, rout)
		close(outDone)
	}()
	go func() {
		_, _ = io.Copy(&errBuf, rerr)
		close(errDone)
	}()
	code = fn()
	_ = wout.Close()
	_ = werr.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	<-outDone
	<-errDone
	_ = rout.Close()
	_ = rerr.Close()
	return outBuf.String(), errBuf.String(), code
}

func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v\n--- got ---\n%s", name, err, got)
	}
	if string(want) != got {
		t.Fatalf("golden %s mismatch\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func normalizeCLI(s, cfgPath, digest string) string {
	s = strings.ReplaceAll(s, cfgPath, "CFG")
	if digest != "" {
		s = strings.ReplaceAll(s, digest, "DIGEST")
	}
	return s
}

func TestStatusGoldenConfigNotLive(t *testing.T) {
	p := writeCfg(t, minimalCfgJSON())
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := captureOut(t, func() int { return run([]string{"status", "-c", p}) })
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if strings.Contains(out, "\033[") {
		t.Fatalf("table on a pipe must not use colour: %q", out)
	}
	if !strings.Contains(out, "config, not live") {
		t.Fatalf("expected not-live marker:\n%s", out)
	}
	assertGolden(t, "status_not_live.txt", normalizeCLI(out, p, cfg.Digest()))
}

func TestStatusGoldenJSONNotLive(t *testing.T) {
	p := writeCfg(t, minimalCfgJSON())
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := captureOut(t, func() int {
		return run([]string{"status", "--json", "-c", p})
	})
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if strings.Contains(out, "\033[") {
		t.Fatalf("--json must never use colour: %q", out)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["live"] != false {
		t.Fatalf("live=%v", payload["live"])
	}
	if payload["source"] != "config" {
		t.Fatalf("source=%v", payload["source"])
	}
	if _, ok := payload["started_at"]; ok {
		t.Fatal("config fallback must not invent started_at")
	}
	if strings.Contains(out, "jwks_fetched_at") {
		t.Fatal("config fallback must not invent JWKS timestamps")
	}
	assertGolden(t, "status_not_live.json", normalizeCLI(out, p, cfg.Digest()))
}

func TestStatusLiveAdmin(t *testing.T) {
	up := startTCP(t)
	admin := startAdmin(t, `{
  "version": "dev",
  "commit": "unknown",
  "started_at": "2026-12-06T18:00:00Z",
  "config_digest": "LIVE_DIGEST",
  "routes": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"origin": "http://127.0.0.1:8091", "reachable": true},
    "extensions": ["tasks"]
  }],
  "auth": {"issuers": [{"issuer": "http://127.0.0.1:8092/as", "jwks_fetched_at": "", "key_ids": []}]}
}`, http.StatusOK, http.StatusOK)
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "` + admin + `"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://` + up + `/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, errOut, code := captureOut(t, func() int { return run([]string{"status", "-c", p}) })
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if strings.Contains(out, "\033[") {
		t.Fatalf("pipe must not colour: %q", out)
	}
	if !strings.Contains(out, "(live)") {
		t.Fatalf("expected live marker:\n%s", out)
	}
	if !strings.Contains(out, "2026-12-06T18:00:00Z") {
		t.Fatalf("missing started_at:\n%s", out)
	}
	if !strings.Contains(out, "yes") {
		t.Fatalf("missing reachable:\n%s", out)
	}
	if !strings.Contains(out, "(not fetched)") {
		t.Fatalf("empty JWKS must not be invented:\n%s", out)
	}

	js, errOut, code := captureOut(t, func() int {
		return run([]string{"status", "--json", "-c", p})
	})
	if code != 0 {
		t.Fatalf("json code %d stderr %q", code, errOut)
	}
	if strings.Contains(js, "\033[") {
		t.Fatal("json coloured")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(js), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["live"] != true || payload["source"] != "admin" {
		t.Fatalf("payload %#v", payload)
	}
	if payload["started_at"] != "2026-12-06T18:00:00Z" {
		t.Fatalf("started_at %v", payload["started_at"])
	}
}

func TestDoctorGoldenOffline(t *testing.T) {
	p := writeCfg(t, minimalCfgJSON())
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if code != 1 {
		t.Fatalf("code %d want 1 stderr %q\n%s", code, errOut, out)
	}
	if strings.Contains(out, "\033[") {
		t.Fatalf("pipe must not colour: %q", out)
	}
	assertGolden(t, "doctor_offline.txt", normalizeCLI(out, p, cfg.Digest()))
}

func TestDoctorGoldenBadConfig(t *testing.T) {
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
	out, errOut, code := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if code != 1 {
		t.Fatalf("code %d want 1 stderr %q", code, errOut)
	}
	assertGolden(t, "doctor_bad_config.txt", normalizeCLI(out, p, ""))
}

func TestDoctorMissingConfig(t *testing.T) {
	out, errOut, code := captureOut(t, func() int { return run([]string{"doctor"}) })
	if code != 2 {
		t.Fatalf("code %d want 2 stdout %q stderr %q", code, out, errOut)
	}
	if !strings.Contains(errOut, "doctor needs -c FILE") {
		t.Fatalf("stderr %q", errOut)
	}
}

func TestDoctorHelpGolden(t *testing.T) {
	out, errOut, code := captureOut(t, func() int { return run([]string{"doctor", "-h"}) })
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	assertGolden(t, "doctor_help.txt", out)
}

func TestStatusHelpGolden(t *testing.T) {
	out, errOut, code := captureOut(t, func() int { return run([]string{"status", "-h"}) })
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	assertGolden(t, "status_help.txt", out)
}

func TestDoctorAllPass(t *testing.T) {
	up := startTCP(t)
	admin := startAdmin(t, `{}`, http.StatusOK, http.StatusOK)
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "` + admin + `"},
  "auth": {"mode": "none"},
  "audit": {"sink": "file", "path": ` + jsonQuote(auditPath) + `},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://` + up + `/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, errOut, code := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if code != 0 {
		t.Fatalf("code %d stderr %q\n%s", code, errOut, out)
	}
	if strings.Contains(out, "FAIL") {
		t.Fatalf("unexpected FAIL:\n%s", out)
	}
	if !strings.Contains(out, "PASS  config.load") {
		t.Fatalf("missing config.load:\n%s", out)
	}
	if !strings.Contains(out, "PASS  upstream.fixture") {
		t.Fatalf("missing upstream:\n%s", out)
	}
	if !strings.Contains(out, "PASS  admin.healthz") || !strings.Contains(out, "PASS  admin.readyz") {
		t.Fatalf("missing admin http:\n%s", out)
	}
	if !strings.Contains(out, "PASS  audit.sink") {
		t.Fatalf("missing audit:\n%s", out)
	}
}

func TestDoctorDoesNotPOSTUpstream(t *testing.T) {
	posted := false
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posted = true
		}
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://` + ln.Addr().String() + `/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	_, _, _ = captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if posted {
		t.Fatal("doctor posted to upstream /mcp")
	}
}

func TestDoctorNonLoopbackAuthHint(t *testing.T) {
	cert := filepath.Join(t.TempDir(), "missing.crt")
	key := filepath.Join(t.TempDir(), "missing.key")
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "0.0.0.0:9090", "token_env": "EMGP_TEST_ADMIN_TOKEN", "tls_cert_file": "` + cert + `", "tls_key_file": "` + key + `"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://127.0.0.1:8091/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, _, code := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if code != 1 {
		t.Fatalf("code %d\n%s", code, out)
	}
	if !strings.Contains(out, "FAIL  admin.auth") {
		t.Fatalf("expected admin.auth fail:\n%s", out)
	}
	if !strings.Contains(out, "hint:") {
		t.Fatalf("missing hint:\n%s", out)
	}
}

func TestStatusTableColour(t *testing.T) {
	reach := true
	unreach := false
	v := statusView{
		Live:         true,
		Version:      "dev",
		Commit:       "unknown",
		StartedAt:    "2026-12-06T18:00:00Z",
		ConfigDigest: "DIGEST",
		Listen:       "127.0.0.1:8080",
		Admin:        "127.0.0.1:9090",
		AdminURL:     "http://127.0.0.1:9090/admin/v1/status",
		Routes: []statusRouteView{
			{ID: "ok", Path: "/mcp", Resource: "http://127.0.0.1:8080/mcp", Origin: "http://127.0.0.1:8091", Reachable: &reach},
			{ID: "down", Path: "/other", Resource: "http://127.0.0.1:8080/other", Origin: "http://127.0.0.1:8099", Reachable: &unreach, LastError: "tcp dial failed"},
		},
	}
	var colorBuf, plainBuf bytes.Buffer
	writeStatusTable(&colorBuf, true, v)
	writeStatusTable(&plainBuf, false, v)
	if !strings.Contains(colorBuf.String(), ansiGreen) || !strings.Contains(colorBuf.String(), ansiRed) {
		t.Fatalf("expected colour for reachable/unreachable:\n%s", colorBuf.String())
	}
	if strings.Contains(plainBuf.String(), "\033[") {
		t.Fatalf("plain table coloured:\n%s", plainBuf.String())
	}
}

func TestDoctorColourAndJSONNeverColoured(t *testing.T) {
	rep := &checkReport{}
	rep.pass("config.load", "ok")
	rep.fail("upstream.fixture", "tcp dial failed", "start the upstream")
	rep.skip("admin.healthz", "not reachable", "serve first")
	var colorBuf bytes.Buffer
	writeDoctor(&colorBuf, true, "CFG", rep)
	if !strings.Contains(colorBuf.String(), ansiGreen) || !strings.Contains(colorBuf.String(), ansiRed) || !strings.Contains(colorBuf.String(), ansiYellow) {
		t.Fatalf("expected PASS/FAIL/SKIP colour:\n%s", colorBuf.String())
	}
	t.Setenv("NO_COLOR", "1")
	if writerColor(os.Stdout) {
		t.Fatal("NO_COLOR must disable colour")
	}
}

func TestWriterColorPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if writerColor(w) {
		t.Fatal("pipe is not a TTY")
	}
	if writerColor(&bytes.Buffer{}) {
		t.Fatal("buffer is not a TTY")
	}
}

func TestTCPDialURLDefaultPort(t *testing.T) {
	if err := tcpDialURL("://bad", tcpCheckTimeout); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestStatusInvalidConfig(t *testing.T) {
	p := writeCfg(t, `{`)
	_, errOut, code := captureOut(t, func() int { return run([]string{"status", "-c", p}) })
	if code != 1 {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
}

func TestStatusNeedsConfig(t *testing.T) {
	_, errOut, code := captureOut(t, func() int { return run([]string{"status"}) })
	if code != 2 || !strings.Contains(errOut, "status needs -c FILE") {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
}

func TestStatusLiveUnauthorizedFallsBack(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/admin/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "` + ln.Addr().String() + `"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://127.0.0.1:8091/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, _, code := captureOut(t, func() int { return run([]string{"status", "-c", p}) })
	if code != 0 {
		t.Fatal(code)
	}
	if !strings.Contains(out, "not live") {
		t.Fatalf("401 must fall back to config:\n%s", out)
	}
}

func TestDoctorReadyzFail(t *testing.T) {
	up := startTCP(t)
	admin := startAdmin(t, `{}`, http.StatusOK, http.StatusServiceUnavailable)
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "` + admin + `"},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://` + up + `/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, _, code := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if code != 1 {
		t.Fatalf("code %d\n%s", code, out)
	}
	if !strings.Contains(out, "FAIL  admin.readyz") {
		t.Fatalf("expected readyz fail:\n%s", out)
	}
}

func TestDoctorAuditNotWritable(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	auditPath := filepath.Join(blocked, "audit.jsonl")
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9090"},
  "auth": {"mode": "none"},
  "audit": {"sink": "file", "path": ` + jsonQuote(auditPath) + `},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://127.0.0.1:8091/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, _, code := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if code != 1 {
		t.Fatalf("code %d\n%s", code, out)
	}
	if !strings.Contains(out, "FAIL  audit.sink") {
		t.Fatalf("expected audit fail:\n%s", out)
	}
}

func TestDoctorNonLoopbackAuthPass(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "admin.crt")
	key := filepath.Join(dir, "admin.key")
	if err := os.WriteFile(cert, []byte("not-a-real-cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("not-a-real-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EMGP_TEST_ADMIN_TOKEN", "test-admin-token")
	body := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "0.0.0.0:9090", "token_env": "EMGP_TEST_ADMIN_TOKEN", "tls_cert_file": ` + jsonQuote(cert) + `, "tls_key_file": ` + jsonQuote(key) + `},
  "auth": {"mode": "none"},
  "servers": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://127.0.0.1:8091/mcp", "credential": {"type": "none"}}
  }]
}`
	p := writeCfg(t, body)
	out, _, _ := captureOut(t, func() int { return run([]string{"doctor", "-c", p}) })
	if !strings.Contains(out, "PASS  admin.auth") {
		t.Fatalf("expected admin.auth pass:\n%s", out)
	}
	if strings.Contains(out, "test-admin-token") {
		t.Fatal("must not print the admin token")
	}
}

func TestHostAndAddrLoopback(t *testing.T) {
	if !hostLoopback("127.0.0.1") || !hostLoopback("localhost") || !hostLoopback("::1") {
		t.Fatal("loopback hosts")
	}
	if hostLoopback("203.0.113.10") || addrLoopback("not-an-addr") {
		t.Fatal("non-loopback")
	}
	if !addrLoopback("127.0.0.1:9090") {
		t.Fatal("loopback addr")
	}
}

func TestPaintAndJWKSCell(t *testing.T) {
	if paint(false, ansiGreen, "PASS") != "PASS" {
		t.Fatal("plain")
	}
	got := paint(true, ansiGreen, "PASS")
	if !strings.Contains(got, ansiGreen) || !strings.HasSuffix(got, ansiReset) {
		t.Fatalf("%q", got)
	}
	if jwksCell(statusIssuerView{}) != "(not fetched)" {
		t.Fatal("empty JWKS")
	}
	if jwksCell(statusIssuerView{JWKSFetchedAt: "2026-01-01T00:00:00Z"}) != "2026-01-01T00:00:00Z" {
		t.Fatal("reported JWKS time")
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func startTCP(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return ln.Addr().String()
}

func startAdmin(t *testing.T, statusBody string, health, ready int) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/admin/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(statusBody))
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(health)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(ready)
		_, _ = w.Write([]byte("ready\n"))
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}

func TestReadableConfigFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "tls.crt")
	if err := os.WriteFile(p, []byte("cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := readableConfigFile(p); err != nil {
		t.Fatal(err)
	}
	if err := readableConfigFile(filepath.Join(dir, "missing.crt")); err == nil {
		t.Fatal("expected missing file to fail")
	}
	if err := readableConfigFile(""); err == nil {
		t.Fatal("expected empty path to fail")
	}
}

func TestCheckedAdminURL(t *testing.T) {
	cfg := &config.Config{}
	cfg.Admin.Addr = "127.0.0.1:9090"
	got, err := checkedAdminURL(cfg, "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://127.0.0.1:9090/healthz" {
		t.Fatalf("got %q", got)
	}
	cfg.Admin.Addr = "0.0.0.0:9090"
	if _, err := checkedAdminURL(cfg, "/healthz"); err == nil {
		t.Fatal("expected http non-loopback to fail")
	}
	cfg.Admin.TLSCertFile = "cert.pem"
	got, err = checkedAdminURL(cfg, "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://0.0.0.0:9090/healthz" {
		t.Fatalf("got %q", got)
	}
}

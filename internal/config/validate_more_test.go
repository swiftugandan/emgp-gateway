package config_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func parseOrErr(t *testing.T, raw string) error {
	t.Helper()
	_, err := config.Parse([]byte(raw))
	return err
}

func TestValidateBranches(t *testing.T) {
	cases := []struct {
		name string
		mut  func(string) string
		want string
	}{
		{"bad listen", func(s string) string {
			return strings.Replace(s, `"addr": "127.0.0.1:8080"`, `"addr": "not-an-addr"`, 1)
		}, "host:port"},
		{"empty versions", func(s string) string {
			return strings.Replace(s, `"supported_versions": ["2026-07-28"]`, `"supported_versions": [""]`, 1)
		}, "protocol.supported_versions"},
		{"bad log level", func(s string) string {
			return strings.Replace(s, `"level": "info"`, `"level": "verbose"`, 1)
		}, "log.level"},
		{"bad log format", func(s string) string {
			return strings.Replace(s, `"format": "json"`, `"format": "xml"`, 1)
		}, "log.format"},
		{"hs256", func(s string) string {
			return strings.Replace(s, `"accepted_algs": ["RS256", "ES256"]`, `"accepted_algs": ["HS256"]`, 1)
		}, "accepted_algs"},
		{"none alg", func(s string) string {
			return strings.Replace(s, `"accepted_algs": ["RS256", "ES256"]`, `"accepted_algs": ["none"]`, 1)
		}, "accepted_algs"},
		{"file audit no path", func(s string) string {
			return strings.Replace(s, `"sink": "stdout", "path": ""`, `"sink": "file", "path": ""`, 1)
		}, "audit.path"},
		{"bad audit sink", func(s string) string {
			return strings.Replace(s, `"sink": "stdout"`, `"sink": "s3"`, 1)
		}, "audit.sink"},
		{"bad on_failure", func(s string) string {
			return strings.Replace(s, `"on_failure": "fail_closed"`, `"on_failure": "panic"`, 1)
		}, "audit.on_failure"},
		{"bad auth mode", func(s string) string {
			return strings.Replace(s, `"mode": "jwt"`, `"mode": "basic"`, 1)
		}, "auth.mode"},
		{"static missing env", func(s string) string {
			return strings.Replace(s, `"value_env": "EMGP_UPSTREAM_TOKEN"`, `"value_env": ""`, 1)
		}, "value_env"},
		{"oauth missing secret", func(s string) string {
			return strings.Replace(s,
				`"credential": {"type": "static", "header": "Authorization", "value_env": "EMGP_UPSTREAM_TOKEN", "prefix": "Bearer "}`,
				`"credential": {"type": "oauth_client_credentials", "token_url": "http://127.0.0.1:9/token", "client_id": "c"}`, 1)
		}, "client_secret_env"},
		{"resource empty", func(s string) string {
			return strings.Replace(s, `"resource": "http://127.0.0.1:8080/mcp"`, `"resource": ""`, 1)
		}, "servers[0].resource"},
		{"ftp resource", func(s string) string {
			return strings.Replace(s, `"resource": "http://127.0.0.1:8080/mcp"`, `"resource": "ftp://127.0.0.1/mcp"`, 1)
		}, "servers[0].resource"},
		{"issuer query", func(s string) string {
			return strings.Replace(s, `"issuer": "http://127.0.0.1:8092/as"`, `"issuer": "http://127.0.0.1:8092/as?x=1"`, 1)
		}, "issuer"},
		{"http issuer remote", func(s string) string {
			return strings.Replace(s, `"issuer": "http://127.0.0.1:8092/as"`, `"issuer": "http://example.com/as"`, 1)
		}, "loopback"},
		{"bad task store", func(s string) string {
			return strings.Replace(s, `"store": "memory"`, `"store": "redis"`, 1)
		}, "state.tasks.store"},
		{"empty path", func(s string) string {
			return strings.Replace(s, `"path": "/mcp"`, `"path": "mcp"`, 1)
		}, "servers[0].path"},
		{"empty id", func(s string) string {
			return strings.Replace(s, `"id": "fixture"`, `"id": ""`, 1)
		}, "servers[0].id"},
	}
	base := validJSON()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := parseOrErr(t, tc.mut(base))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q in %v", tc.want, err)
			}
		})
	}
}

func TestDuplicateRouteIDAndPath(t *testing.T) {
	raw := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9090"},
  "auth": {"mode": "none"},
  "servers": [
    {"id": "a", "path": "/mcp", "resource": "http://127.0.0.1:8080/mcp", "upstream": {"url": "http://127.0.0.1:9/mcp", "credential": {"type": "none"}}},
    {"id": "a", "path": "/other", "resource": "http://127.0.0.1:8080/other", "upstream": {"url": "http://127.0.0.1:9/mcp", "credential": {"type": "none"}}}
  ]
}`
	err := parseOrErr(t, raw)
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("%v", err)
	}
	raw = strings.Replace(raw, `"id": "a", "path": "/other"`, `"id": "b", "path": "/mcp"`, 1)
	err = parseOrErr(t, raw)
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("%v", err)
	}
}

func TestDurationRoundTripAndDefaults(t *testing.T) {
	cfg, err := config.Parse([]byte(validJSON()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Limits.UpstreamTimeout.Duration() != 30*time.Second {
		t.Fatal(cfg.Limits.UpstreamTimeout.Duration())
	}
	b, err := cfg.Limits.UpstreamTimeout.MarshalJSON()
	if err != nil || string(b) != `"30s"` {
		t.Fatalf("%s %v", b, err)
	}
	empty := &config.Config{}
	empty.ApplyDefaults()
	if empty.Listen.Addr == "" || empty.Auth.Mode != "jwt" {
		t.Fatalf("%+v", empty)
	}
	if err := empty.Validate(); err == nil {
		t.Fatal("jwt default without issuers should fail")
	}
}

func TestAuthNoneSkipsIssuers(t *testing.T) {
	raw := `{
  "version": 1,
  "listen": {"addr": "127.0.0.1:8080"},
  "admin": {"addr": "127.0.0.1:9090"},
  "auth": {"mode": "none"},
  "servers": [{"id": "a", "path": "/mcp", "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"url": "http://127.0.0.1:9/mcp", "credential": {"type": "none"}}}]
}`
	if _, err := config.Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := config.Load("/no/such/gateway.json"); err == nil {
		t.Fatal("expected error")
	}
}

func TestFieldErrorEmpty(t *testing.T) {
	var fe config.FieldErrors
	if fe.Error() != "" {
		t.Fatal(fe.Error())
	}
	_ = os.DevNull
}

func TestOAuthCredentialOK(t *testing.T) {
	raw := strings.Replace(validJSON(),
		`"credential": {"type": "static", "header": "Authorization", "value_env": "EMGP_UPSTREAM_TOKEN", "prefix": "Bearer "}`,
		`"credential": {"type": "oauth_client_credentials", "token_url": "http://127.0.0.1:9/token", "client_id": "c", "client_secret_env": "S"}`, 1)
	if _, err := config.Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestLocalhostResourceAllowed(t *testing.T) {
	raw := strings.Replace(validJSON(), `"resource": "http://127.0.0.1:8080/mcp"`, `"resource": "http://localhost:8080/mcp"`, 1)
	if _, err := config.Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPSRemoteResourceAllowed(t *testing.T) {
	raw := strings.Replace(validJSON(), `"resource": "http://127.0.0.1:8080/mcp"`, `"resource": "https://gw.example/mcp"`, 1)
	if _, err := config.Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestBadDurationRejected(t *testing.T) {
	raw := strings.Replace(validJSON(), `"upstream_timeout": "30s"`, `"upstream_timeout": "forever"`, 1)
	if _, err := config.Parse([]byte(raw)); err == nil {
		t.Fatal("expected duration error")
	}
}

func TestLimitsMustBePositive(t *testing.T) {
	cfg, err := config.Parse([]byte(validJSON()))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Limits.MaxRequestBytes = 0
	cfg.Limits.MaxResponseBytes = 0
	cfg.Limits.UpstreamTimeout = 0
	cfg.Limits.ShutdownGrace = 0
	cfg.State.Tasks.MaxTTL = 0
	cfg.State.Events.CursorTTL = 0
	err = cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "limits.max_request_bytes") {
		t.Fatalf("%v", err)
	}
}

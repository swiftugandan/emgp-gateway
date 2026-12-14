package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
)

type Config struct {
	ProfileVersion string       `json:"profile_version"`
	Gateway        Gateway      `json:"gateway"`
	Fixture        Fixture      `json:"fixture"`
	Auth           Auth         `json:"auth"`
	Expectations   Expectations `json:"expectations"`
	Hooks          Hooks        `json:"hooks"`
	Run            Run          `json:"run"`
}

type Auth struct {
	Enabled             bool   `json:"enabled"`
	AuthorityURL        string `json:"authority_url"`
	ResourceMetadataURL string `json:"resource_metadata_url"`
	Issuer              string `json:"issuer"`
	Audience            string `json:"audience"`
	ClientID            string `json:"client_id"`
	ClientSecretEnv     string `json:"client_secret_env"`
	IdPClientID         string `json:"idp_client_id"`
	IdPClientSecretEnv  string `json:"idp_client_secret_env"`
	AdminTokenEnv       string `json:"admin_token_env"`
	RequiredScope       string `json:"required_scope"`
	AllowInsecureHTTP   bool   `json:"allow_insecure_http"`
}

type Gateway struct {
	Name                    string            `json:"name"`
	Endpoint                string            `json:"endpoint"`
	ProtocolVersion         string            `json:"protocol_version"`
	BearerTokenEnv          string            `json:"bearer_token_env"`
	SecondaryBearerTokenEnv string            `json:"secondary_bearer_token_env"`
	Timeout                 string            `json:"timeout"`
	Headers                 map[string]string `json:"headers"`
	ReplicaEndpoints        []string          `json:"replica_endpoints"`
	AllowInsecureHTTP       bool              `json:"allow_insecure_http"`
}

type Fixture struct {
	ControlURL string `json:"control_url"`
}

// Hooks names environment variables whose values are absolute paths of
// harness-provided executables. The runner invokes each path with no
// arguments. Missing or empty variables cause the dependent test to SKIP,
// never PASS.
type Hooks struct {
	AuditFailCommandEnv           string `json:"audit_fail_command_env"`
	AuditRestoreCommandEnv        string `json:"audit_restore_command_env"`
	ConfigReloadInvalidCommandEnv string `json:"config_reload_invalid_command_env"`
	PolicyUnavailableCommandEnv   string `json:"policy_unavailable_command_env"`
	PolicyRestoreCommandEnv       string `json:"policy_restore_command_env"`
	AuditOnFailure                string `json:"audit_on_failure"`
}

type Expectations struct {
	ServerInfoName                     string   `json:"server_info_name"`
	RequireServerInfo                  bool     `json:"require_server_info"`
	RequiredCapabilityPaths            []string `json:"required_capability_paths"`
	ProtectedTool                      string   `json:"protected_tool"`
	ExpectAnonymousProtectedToolDenied bool     `json:"expect_anonymous_protected_tool_denied"`
	ExpectCrossPrincipalTaskDenied     bool     `json:"expect_cross_principal_task_denied"`
	ExpectCrossPrincipalEventDenied    bool     `json:"expect_cross_principal_event_denied"`
	AllowMissingProtocolHeaderLegacy   bool     `json:"allow_missing_protocol_header_legacy"`
	MaximumRequestBytes                int64    `json:"maximum_request_bytes"`
	RevocationBound                    string   `json:"revocation_bound"`
}

type Run struct {
	Include      []string `json:"include"`
	Exclude      []string `json:"exclude"`
	ReportPath   string   `json:"report_path"`
	JUnitPath    string   `json:"junit_path"`
	MaxBodyBytes int64    `json:"max_body_bytes"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	if c.ProfileVersion == "" {
		c.ProfileVersion = "0.3.0"
	}
	if c.Gateway.Endpoint == "" {
		return errors.New("gateway.endpoint is required")
	}
	gatewayURL, err := url.Parse(c.Gateway.Endpoint)
	if err != nil || gatewayURL.Scheme == "" || gatewayURL.Host == "" || (gatewayURL.Scheme != "http" && gatewayURL.Scheme != "https") || gatewayURL.User != nil || gatewayURL.Fragment != "" {
		return errors.New("gateway.endpoint must be an absolute HTTP(S) URL without user-info or fragment")
	}
	if gatewayURL.Scheme == "http" && !isLoopbackHostname(gatewayURL.Hostname()) && !c.Gateway.AllowInsecureHTTP {
		return errors.New("gateway.endpoint uses HTTP for a non-loopback host; use HTTPS or explicitly set gateway.allow_insecure_http for an isolated test network")
	}
	if c.Gateway.ProtocolVersion == "" {
		c.Gateway.ProtocolVersion = "2026-07-28"
	}
	if c.Gateway.Timeout == "" {
		c.Gateway.Timeout = "8s"
	}
	if _, err := time.ParseDuration(c.Gateway.Timeout); err != nil {
		return fmt.Errorf("gateway.timeout: %w", err)
	}
	if c.Fixture.ControlURL != "" {
		controlURL, err := url.Parse(c.Fixture.ControlURL)
		if err != nil || controlURL.Scheme == "" || controlURL.Host == "" || (controlURL.Scheme != "http" && controlURL.Scheme != "https") || controlURL.User != nil || controlURL.Fragment != "" {
			return errors.New("fixture.control_url must be an absolute HTTP(S) URL without user-info or fragment")
		}
		if controlURL.Scheme == "http" && !isLoopbackHostname(controlURL.Hostname()) && !c.Gateway.AllowInsecureHTTP {
			return errors.New("fixture.control_url uses HTTP for a non-loopback host; use HTTPS or explicitly set gateway.allow_insecure_http for an isolated test network")
		}
	}
	if c.Run.ReportPath == "" {
		c.Run.ReportPath = "emgp-report.json"
	}
	if c.Run.MaxBodyBytes <= 0 {
		c.Run.MaxBodyBytes = 4 << 20
	}
	if c.Expectations.MaximumRequestBytes < 0 {
		return errors.New("expectations.maximum_request_bytes cannot be negative")
	}
	if bound := strings.TrimSpace(c.Expectations.RevocationBound); bound != "" {
		d, err := time.ParseDuration(bound)
		if err != nil {
			return fmt.Errorf("expectations.revocation_bound: %w", err)
		}
		if d < 0 {
			return errors.New("expectations.revocation_bound cannot be negative")
		}
		if d > 30*time.Second {
			return errors.New("expectations.revocation_bound exceeds the runner's 30s safety ceiling")
		}
	}
	switch strings.ToLower(strings.TrimSpace(c.Hooks.AuditOnFailure)) {
	case "", "fail_open", "fail_closed":
	default:
		return errors.New("hooks.audit_on_failure must be fail_open, fail_closed, or empty")
	}
	if c.Auth.Enabled {
		for name, value := range map[string]string{"auth.authority_url": c.Auth.AuthorityURL, "auth.issuer": c.Auth.Issuer, "auth.audience": c.Auth.Audience, "auth.client_id": c.Auth.ClientID, "auth.client_secret_env": c.Auth.ClientSecretEnv} {
			if value == "" {
				return fmt.Errorf("%s is required when auth.enabled is true", name)
			}
		}
		urls := map[string]string{"auth.authority_url": c.Auth.AuthorityURL, "auth.issuer": c.Auth.Issuer, "auth.audience": c.Auth.Audience}
		if c.Auth.ResourceMetadataURL != "" {
			urls["auth.resource_metadata_url"] = c.Auth.ResourceMetadataURL
		}
		for name, value := range urls {
			u, err := url.Parse(value)
			if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
				return fmt.Errorf("%s must be an absolute HTTP(S) URL without user-info or fragment", name)
			}
			if u.Scheme == "http" && !isLoopbackHostname(u.Hostname()) && !c.Auth.AllowInsecureHTTP {
				return fmt.Errorf("%s uses HTTP for a non-loopback host; use HTTPS or explicitly set auth.allow_insecure_http for an isolated test network", name)
			}
			if name == "auth.issuer" && u.RawQuery != "" {
				return errors.New("auth.issuer must not contain a query component")
			}
		}
	}
	return nil
}

func (c Config) Token() string {
	if c.Gateway.BearerTokenEnv == "" {
		return ""
	}
	return os.Getenv(c.Gateway.BearerTokenEnv)
}

func (c Config) SecondaryToken() string {
	if c.Gateway.SecondaryBearerTokenEnv == "" {
		return ""
	}
	return os.Getenv(c.Gateway.SecondaryBearerTokenEnv)
}

func (c Config) AuthClientSecret() string {
	if c.Auth.ClientSecretEnv == "" {
		return ""
	}
	return os.Getenv(c.Auth.ClientSecretEnv)
}

func (c Config) AuthAdminToken() string {
	if c.Auth.AdminTokenEnv == "" {
		return ""
	}
	return os.Getenv(c.Auth.AdminTokenEnv)
}

func (c Config) AuthIdPClientID() string {
	if c.Auth.IdPClientID != "" {
		return c.Auth.IdPClientID
	}
	return c.Auth.ClientID
}

func (c Config) AuthIdPClientSecret() string {
	if c.Auth.IdPClientSecretEnv != "" {
		return os.Getenv(c.Auth.IdPClientSecretEnv)
	}
	return c.AuthClientSecret()
}

func isLoopbackHostname(host string) bool {
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

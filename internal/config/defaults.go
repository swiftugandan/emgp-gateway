package config

import "time"

const (
	DefaultMaxRequestBytes  int64 = 1 << 20
	DefaultMaxResponseBytes int64 = 8 << 20
	DefaultUpstreamTimeout        = Duration(30 * time.Second)
	DefaultShutdownGrace          = Duration(20 * time.Second)
	DefaultClockSkew              = Duration(60 * time.Second)
	DefaultJWKSMinRefresh         = Duration(30 * time.Second)
	DefaultTaskMaxTTL             = Duration(24 * time.Hour)
	DefaultCursorTTL              = Duration(24 * time.Hour)
	DefaultProtocolVersion        = "2026-07-28"
)

// ApplyDefaults fills zero-value fields. It does not validate.
func (c *Config) ApplyDefaults() {
	if c.Version == 0 {
		c.Version = 1
	}
	if c.Listen.Addr == "" {
		c.Listen.Addr = "127.0.0.1:8080"
	}
	if c.Admin.Addr == "" {
		c.Admin.Addr = "127.0.0.1:9090"
	}
	if len(c.Protocol.SupportedVersions) == 0 {
		c.Protocol.SupportedVersions = []string{DefaultProtocolVersion}
	}
	if c.Limits.MaxRequestBytes == 0 {
		c.Limits.MaxRequestBytes = DefaultMaxRequestBytes
	}
	if c.Limits.MaxResponseBytes == 0 {
		c.Limits.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if c.Limits.UpstreamTimeout == 0 {
		c.Limits.UpstreamTimeout = DefaultUpstreamTimeout
	}
	if c.Limits.ShutdownGrace == 0 {
		c.Limits.ShutdownGrace = DefaultShutdownGrace
	}
	if c.Auth.Mode == "" {
		c.Auth.Mode = "jwt"
	}
	if len(c.Auth.AcceptedAlgs) == 0 {
		c.Auth.AcceptedAlgs = []string{"RS256", "ES256"}
	}
	if c.Auth.RequireTyp == "" {
		c.Auth.RequireTyp = "at+jwt"
	}
	if c.Auth.ClockSkew == 0 {
		c.Auth.ClockSkew = DefaultClockSkew
	}
	if c.Auth.JWKSMinRefresh == 0 {
		c.Auth.JWKSMinRefresh = DefaultJWKSMinRefresh
	}
	if c.State.Tasks.Store == "" {
		c.State.Tasks.Store = "memory"
	}
	if c.State.Tasks.MaxTTL == 0 {
		c.State.Tasks.MaxTTL = DefaultTaskMaxTTL
	}
	if c.State.Events.CursorTTL == 0 {
		c.State.Events.CursorTTL = DefaultCursorTTL
	}
	if c.Audit.Sink == "" {
		c.Audit.Sink = "stdout"
	}
	if c.Audit.OnFailure == "" {
		c.Audit.OnFailure = "fail_closed"
	}
	if c.Telemetry.Tracing == "" {
		c.Telemetry.Tracing = "w3c"
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.Format == "" {
		c.Log.Format = "json"
	}
	for i := range c.Servers {
		r := &c.Servers[i]
		if r.Path == "" {
			r.Path = "/mcp"
		}
		if r.Upstream.Credential.Type == "" {
			r.Upstream.Credential.Type = "none"
		}
		if r.Upstream.Credential.Header == "" && r.Upstream.Credential.Type == "static" {
			r.Upstream.Credential.Header = "Authorization"
		}
		if r.Upstream.Credential.Prefix == "" && r.Upstream.Credential.Type == "static" {
			r.Upstream.Credential.Prefix = "Bearer "
		}
	}
}

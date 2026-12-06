package config

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Validate returns every problem at once. Call ApplyDefaults first.
func (c *Config) Validate() error {
	var errs FieldErrors
	if c.Version != 1 {
		errs = append(errs, FieldError{Path: "version", Message: "must be 1", Hint: "Set version to 1."})
	}
	validateAddr(&errs, "listen.addr", c.Listen.Addr, true)
	validateAdmin(&errs, c.Admin)
	if len(c.Protocol.SupportedVersions) == 0 {
		errs = append(errs, FieldError{Path: "protocol.supported_versions", Message: "must not be empty", Hint: "Include at least \"2026-07-28\"."})
	}
	for i, v := range c.Protocol.SupportedVersions {
		if strings.TrimSpace(v) == "" {
			errs = append(errs, FieldError{Path: pathf("protocol.supported_versions[%d]", i), Message: "must not be empty", Hint: "Use an MCP protocol date such as 2026-07-28."})
		}
	}
	validateProtocol(&errs, c.Protocol)
	if c.Limits.MaxRequestBytes <= 0 {
		errs = append(errs, FieldError{Path: "limits.max_request_bytes", Message: "must be positive", Hint: "Use 1048576 (1 MiB) unless you have a measured reason to change it."})
	}
	if c.Limits.MaxResponseBytes <= 0 {
		errs = append(errs, FieldError{Path: "limits.max_response_bytes", Message: "must be positive", Hint: "Use 8388608 (8 MiB) as the buffer cap."})
	}
	if c.Limits.UpstreamTimeout <= 0 {
		errs = append(errs, FieldError{Path: "limits.upstream_timeout", Message: "must be a positive duration", Hint: "Use a Go duration string such as \"30s\"."})
	}
	if c.Limits.ShutdownGrace <= 0 {
		errs = append(errs, FieldError{Path: "limits.shutdown_grace", Message: "must be a positive duration", Hint: "Use a Go duration string such as \"20s\"."})
	}
	validateAuth(&errs, c.Auth)
	if len(c.Servers) == 0 {
		errs = append(errs, FieldError{Path: "servers", Message: "must contain at least one route", Hint: "Add a servers[] entry with path, resource and upstream.url."})
	}
	ids := map[string]int{}
	paths := map[string]int{}
	for i := range c.Servers {
		validateRoute(&errs, i, &c.Servers[i], ids, paths)
	}
	switch c.State.Tasks.Store {
	case "memory", "":
	default:
		errs = append(errs, FieldError{Path: "state.tasks.store", Message: "unsupported store " + c.State.Tasks.Store, Hint: "M1 supports \"memory\" only."})
	}
	if c.State.Tasks.MaxTTL <= 0 {
		errs = append(errs, FieldError{Path: "state.tasks.max_ttl", Message: "must be a positive duration", Hint: "Use \"24h\"."})
	}
	if c.State.Events.CursorTTL <= 0 {
		errs = append(errs, FieldError{Path: "state.events.cursor_ttl", Message: "must be a positive duration", Hint: "Use \"24h\"."})
	}
	switch c.Audit.Sink {
	case "stdout", "file":
	default:
		errs = append(errs, FieldError{Path: "audit.sink", Message: "must be stdout or file", Hint: "Use \"stdout\" unless you configure audit.path."})
	}
	if c.Audit.Sink == "file" && c.Audit.Path == "" {
		errs = append(errs, FieldError{Path: "audit.path", Message: "required when audit.sink is file", Hint: "Set a writable JSONL path."})
	}
	switch c.Audit.OnFailure {
	case "fail_closed", "fail_open":
	default:
		errs = append(errs, FieldError{Path: "audit.on_failure", Message: "must be fail_closed or fail_open", Hint: "Default fail_closed for security events."})
	}
	switch strings.ToLower(c.Log.Level) {
	case "debug", "info", "warn", "warning", "error":
	default:
		errs = append(errs, FieldError{Path: "log.level", Message: "must be debug, info, warn or error", Hint: "Use \"info\"."})
	}
	switch strings.ToLower(c.Log.Format) {
	case "json", "text":
	default:
		errs = append(errs, FieldError{Path: "log.format", Message: "must be json or text", Hint: "Use \"json\"."})
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

func validateAdmin(errs *FieldErrors, a Admin) {
	validateAddr(errs, "admin.addr", a.Addr, true)
	host, _, err := net.SplitHostPort(a.Addr)
	if err != nil {
		return
	}
	if isLoopbackHost(host) {
		return
	}
	if a.TokenEnv == "" {
		*errs = append(*errs, FieldError{Path: "admin.token_env", Message: "required for a non-loopback admin listener", Hint: "Set admin.token_env and TLS files, or bind admin.addr to 127.0.0.1."})
	}
	if a.TLSCertFile == "" || a.TLSKeyFile == "" {
		*errs = append(*errs, FieldError{Path: "admin.tls_cert_file", Message: "TLS is required for a non-loopback admin listener", Hint: "Set admin.tls_cert_file and admin.tls_key_file."})
	}
}

func validateAuth(errs *FieldErrors, a Auth) {
	switch a.Mode {
	case "jwt", "none":
	default:
		*errs = append(*errs, FieldError{Path: "auth.mode", Message: "must be jwt or none", Hint: "Use \"jwt\" for the conformance harness."})
	}
	if a.Mode == "none" {
		return
	}
	if len(a.AuthorizationServers) == 0 {
		*errs = append(*errs, FieldError{Path: "auth.authorization_servers", Message: "must contain at least one issuer", Hint: "Add issuer and jwks_uri for the trusted authorization server."})
	}
	for i, as := range a.AuthorizationServers {
		prefix := pathf("auth.authorization_servers[%d]", i)
		validateAbsURL(errs, prefix+".issuer", as.Issuer, true)
		validateAbsURL(errs, prefix+".jwks_uri", as.JWKSURI, false)
	}
	for i, alg := range a.AcceptedAlgs {
		u := strings.ToUpper(alg)
		if u == "NONE" || strings.HasPrefix(u, "HS") {
			*errs = append(*errs, FieldError{Path: pathf("auth.accepted_algs[%d]", i), Message: "alg " + alg + " is not allowed", Hint: "Allow only RS256 and ES256."})
		}
	}
	if a.ClockSkew < 0 {
		*errs = append(*errs, FieldError{Path: "auth.clock_skew", Message: "must not be negative", Hint: "Use \"60s\"."})
	}
	if a.JWKSMinRefresh < 0 {
		*errs = append(*errs, FieldError{Path: "auth.jwks_min_refresh", Message: "must not be negative", Hint: "Use \"30s\"."})
	}
}

func validateRoute(errs *FieldErrors, i int, r *Route, ids, paths map[string]int) {
	p := pathf("servers[%d]", i)
	if r.ID == "" {
		*errs = append(*errs, FieldError{Path: p + ".id", Message: "must not be empty", Hint: "Use a stable route id such as \"fixture\"."})
	} else if prev, ok := ids[r.ID]; ok {
		*errs = append(*errs, FieldError{Path: p + ".id", Message: "duplicate of servers[" + itoa(prev) + "].id", Hint: "Route ids must be unique."})
	} else {
		ids[r.ID] = i
	}
	if r.Path == "" || r.Path[0] != '/' {
		*errs = append(*errs, FieldError{Path: p + ".path", Message: "must be an absolute URL path", Hint: "Use \"/mcp\"."})
	} else if prev, ok := paths[r.Path]; ok {
		*errs = append(*errs, FieldError{Path: p + ".path", Message: "duplicate of servers[" + itoa(prev) + "].path", Hint: "Each path can mount one route."})
	} else {
		paths[r.Path] = i
	}
	validateResourceURL(errs, p+".resource", r.Resource)
	validateAbsURL(errs, p+".upstream.url", r.Upstream.URL, false)
	validateCredential(errs, p+".upstream.credential", r.Upstream.Credential)
}

func validateCredential(errs *FieldErrors, prefix string, c Credential) {
	switch c.Type {
	case "none", "static", "oauth_client_credentials":
	default:
		*errs = append(*errs, FieldError{Path: prefix + ".type", Message: "must be none, static or oauth_client_credentials", Hint: "Use \"none\" or \"static\" with value_env."})
	}
	if c.Value != "" {
		*errs = append(*errs, FieldError{Path: prefix + ".value", Message: "inline secrets are not allowed", Hint: "Set value_env or value_file instead of value."})
	}
	if c.Type == "static" {
		if c.ValueEnv == "" && c.ValueFile == "" {
			*errs = append(*errs, FieldError{Path: prefix + ".value_env", Message: "static credential needs value_env or value_file", Hint: "Point value_env at a runtime secret such as EMGP_UPSTREAM_TOKEN."})
		}
	}
	if c.Type == "oauth_client_credentials" {
		validateAbsURL(errs, prefix+".token_url", c.TokenURL, false)
		if c.ClientID == "" {
			*errs = append(*errs, FieldError{Path: prefix + ".client_id", Message: "required for oauth_client_credentials", Hint: "Set the OAuth client id."})
		}
		if c.ClientSecretEnv == "" && c.ClientSecretFile == "" {
			*errs = append(*errs, FieldError{Path: prefix + ".client_secret_env", Message: "required for oauth_client_credentials", Hint: "Set client_secret_env. Do not put the secret in the file."})
		}
	}
}

func validateAddr(errs *FieldErrors, path, addr string, required bool) {
	if addr == "" {
		if required {
			*errs = append(*errs, FieldError{Path: path, Message: "must not be empty", Hint: "Use host:port, for example 127.0.0.1:8080."})
		}
		return
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		*errs = append(*errs, FieldError{Path: path, Message: "must be host:port", Hint: "Use 127.0.0.1:8080."})
	}
}

func validateResourceURL(errs *FieldErrors, path, raw string) {
	if raw == "" {
		*errs = append(*errs, FieldError{Path: path, Message: "must be an absolute https URL (http allowed only for loopback)", Hint: "set it to the public URL clients use."})
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" {
		*errs = append(*errs, FieldError{Path: path, Message: "must be an absolute https URL (http allowed only for loopback)", Hint: "set it to the public URL clients use."})
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		*errs = append(*errs, FieldError{Path: path, Message: "must be an absolute https URL (http allowed only for loopback)", Hint: "set it to the public URL clients use."})
		return
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		*errs = append(*errs, FieldError{Path: path, Message: "must be an absolute https URL (http allowed only for loopback)", Hint: "set it to the public URL clients use."})
	}
}

func validateAbsURL(errs *FieldErrors, path, raw string, issuer bool) {
	if raw == "" {
		*errs = append(*errs, FieldError{Path: path, Message: "must be an absolute HTTP(S) URL", Hint: "Use http:// only on loopback."})
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		*errs = append(*errs, FieldError{Path: path, Message: "must be an absolute HTTP(S) URL", Hint: "Use http:// only on loopback."})
		return
	}
	if issuer && u.RawQuery != "" {
		*errs = append(*errs, FieldError{Path: path, Message: "issuer must not contain a query component", Hint: "Drop the query string from the issuer URL."})
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		*errs = append(*errs, FieldError{Path: path, Message: "HTTP is allowed only for loopback hosts", Hint: "Use HTTPS, or bind the peer on 127.0.0.1."})
	}
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSuffix(host, ".")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func pathf(format string, i int) string {
	return strings.Replace(format, "%d", strconv.Itoa(i), 1)
}

func itoa(i int) string { return strconv.Itoa(i) }

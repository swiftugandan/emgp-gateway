package config

// Config is the root gateway configuration. F0 defines every field.
// Workstreams add validation only in validate_<area>.go.
type Config struct {
	Version   int       `json:"version"`
	Listen    Listen    `json:"listen"`
	Admin     Admin     `json:"admin"`
	Protocol  Protocol  `json:"protocol"`
	Limits    Limits    `json:"limits"`
	Auth      Auth      `json:"auth"`
	Servers   []Route   `json:"servers"`
	State     State     `json:"state"`
	Audit     Audit     `json:"audit"`
	Telemetry Telemetry `json:"telemetry"`
	Log       Log       `json:"log"`
}

type Listen struct {
	Addr string `json:"addr"`
}

type Admin struct {
	Addr                  string `json:"addr"`
	TokenEnv              string `json:"token_env"`
	TLSCertFile           string `json:"tls_cert_file"`
	TLSKeyFile            string `json:"tls_key_file"`
	ConformanceReportPath string `json:"conformance_report_path"`
}

type Protocol struct {
	SupportedVersions  []string `json:"supported_versions"`
	AllowLegacyClients bool     `json:"allow_legacy_clients"`
}

type Limits struct {
	MaxRequestBytes  int64    `json:"max_request_bytes"`
	MaxResponseBytes int64    `json:"max_response_bytes"`
	UpstreamTimeout  Duration `json:"upstream_timeout"`
	ShutdownGrace    Duration `json:"shutdown_grace"`
}

type Auth struct {
	Mode                 string                `json:"mode"`
	AuthorizationServers []AuthorizationServer `json:"authorization_servers"`
	AcceptedAlgs         []string              `json:"accepted_algs"`
	RequireTyp           string                `json:"require_typ"`
	ClockSkew            Duration              `json:"clock_skew"`
	JWKSMinRefresh       Duration              `json:"jwks_min_refresh"`
	Revocation           Revocation            `json:"revocation"`
}

type AuthorizationServer struct {
	Issuer  string `json:"issuer"`
	JWKSURI string `json:"jwks_uri"`
}

// Revocation configures RFC 7662 introspection used with JWT validation.
// An empty IntrospectionURL disables introspection.
type Revocation struct {
	IntrospectionURL string   `json:"introspection_url"`
	Bound            Duration `json:"bound"`
	ClientID         string   `json:"client_id"`
	ClientSecretEnv  string   `json:"client_secret_env"`
	ClientSecretFile string   `json:"client_secret_file"`
}

// Route is one servers[] entry. Path is the public mount; Resource is the
// canonical URI used for audience checks and RFC 9728 metadata.
type Route struct {
	ID              string     `json:"id"`
	Path            string     `json:"path"`
	Resource        string     `json:"resource"`
	ScopesSupported []string   `json:"scopes_supported"`
	Upstream        Upstream   `json:"upstream"`
	Policy          Policy     `json:"policy"`
	Extensions      Extensions `json:"extensions"`
}

type Upstream struct {
	URL        string     `json:"url"`
	Credential Credential `json:"credential"`
}

type Credential struct {
	Type             string `json:"type"`
	Header           string `json:"header"`
	ValueEnv         string `json:"value_env"`
	ValueFile        string `json:"value_file"`
	Prefix           string `json:"prefix"`
	TokenURL         string `json:"token_url"`
	ClientID         string `json:"client_id"`
	ClientSecretEnv  string `json:"client_secret_env"`
	ClientSecretFile string `json:"client_secret_file"`
	Resource         string `json:"resource"`
	// Value is rejected by Validate. It exists so DisallowUnknownFields does
	// not hide an inline secret; presence is a validation error.
	Value string `json:"value,omitempty"`
}

// PolicyFileMaxBytes is the cap for servers[].policy.file at validate and on
// every authorize. A larger file is unavailable (fail closed).
const PolicyFileMaxBytes = 1 << 20

type Policy struct {
	// File is an absolute path to a JSON policy document re-read on every
	// authorize. When set, that file is the live source of truth; a missing,
	// unreadable or invalid document denies the request before upstream.
	File          string              `json:"file"`
	DefaultScopes []string            `json:"default_scopes"`
	Tools         map[string]OpPolicy `json:"tools"`
	Prompts       map[string]OpPolicy `json:"prompts"`
	Resources     map[string]OpPolicy `json:"resources"`
	Methods       map[string]OpPolicy `json:"methods"`
}

type OpPolicy struct {
	Scopes []string `json:"scopes"`
}

type Extensions struct {
	Tasks  ExtensionToggle `json:"tasks"`
	Skills ExtensionToggle `json:"skills"`
	UI     ExtensionToggle `json:"ui"`
	Events EventExtension  `json:"events"`
}

type ExtensionToggle struct {
	Enabled bool `json:"enabled"`
}

type EventExtension struct {
	Enabled  bool     `json:"enabled"`
	Delivery []string `json:"delivery"`
}

type State struct {
	Tasks  TaskState  `json:"tasks"`
	Events EventState `json:"events"`
}

type TaskState struct {
	Store  string   `json:"store"`
	MaxTTL Duration `json:"max_ttl"`
}

type EventState struct {
	CursorKeysEnv string   `json:"cursor_keys_env"`
	CursorTTL     Duration `json:"cursor_ttl"`
}

type Audit struct {
	Sink          string `json:"sink"`
	Path          string `json:"path"`
	OnFailure     string `json:"on_failure"`
	RedactSubject bool   `json:"redact_subject"`
}

type Telemetry struct {
	Metrics bool   `json:"metrics"`
	Tracing string `json:"tracing"`
}

type Log struct {
	Level  string `json:"level"`
	Format string `json:"format"`
}

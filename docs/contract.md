# Go interface contract

This file is the interface contract between packages. Workstreams A, B, C and D code against these signatures. Changing a signature here, in `internal/app/wire.go`, or in a config struct needs its own pull request labelled `contract-change`.

The compiled interfaces in `internal/` match this file. If they drift, this file is wrong or the code is wrong. Fix both in the same PR.

F0 considered two shapes and kept the linear pipeline in plan section 3. The alternative was HTTP middleware wrapping. Middleware would hide phase order, and it has no `Applies` predicate for the buffering decision. Each piece of state has one owner: `config.Route` for the snapshot, `pipeline.Exchange` for the request, `proxy.Forwarder` for the upstream call.

## Collision rules

- F0 defines every config struct field in plan section 2.5. Workstreams add validation only in `internal/config/validate_<area>.go`.
- F0 writes `internal/app/wire.go`, which already calls each workstream constructor. Stubs return a no-op stage or hook. Workstreams replace stub bodies inside their own packages and never edit `wire.go`.
- Each workstream edits only its own `conformance/expect.d/<ws>.txt` and `gwerr/reasons_<area>.go`.
- Shared docs: each workstream owns its sections of `docs/config.md` and `docs/errors.md`, marked with `<!-- owner: B -->` blocks.

## `internal/gwerr`

```go
package gwerr

type Reason string // stable snake_case; each documented in docs/errors.md#<reason>

const (
	RPCParseError                 = -32700
	RPCInvalidRequest             = -32600
	RPCMethodNotFound             = -32601
	RPCInvalidParams              = -32602
	RPCInternal                   = -32603
	RPCUnauthorized               = -32001
	RPCForbidden                  = -32003
	RPCHeaderMismatch             = -32020
	RPCMissingCapability          = -32021
	RPCUnsupportedProtocolVersion = -32022
	RPCNotFound                   = -32023
)

type Error struct {
	HTTPStatus      int
	RPCCode         int
	Reason          Reason
	Message         string
	Hint            string
	Retryable       bool
	Data            map[string]any
	WWWAuthenticate string
	Cause           error
}

func (e *Error) Error() string
func (e *Error) Unwrap() error
func (e *Error) DocsURL() string
func As(err error) (*Error, bool)
func Internal(err error) *Error
```

`mcp.WriteError` writes this wire shape:

```json
{"jsonrpc":"2.0","id":"<echoed or null>","error":{"code":-32020,"message":"Mcp-Name header does not match params.name",
 "data":{"reason":"header_mismatch","header":"Mcp-Name","expected":"echo","received":"not-echo",
 "hint":"Set Mcp-Name to the exact tool name in params.name.","retryable":false,
 "docs":"https://github.com/swiftugandan/emgp-gateway/blob/main/docs/errors.md#header_mismatch","requestId":"01J…"}}}
```

Reason files:

- `reasons_core.go` (F0): `request_too_large`, `parse_error`, `invalid_request`, `internal_error`, `upstream_unavailable`, `upstream_timeout`, `upstream_response_too_large`
- `reasons_protocol.go` (A): `header_missing`, `header_mismatch`, `unsupported_protocol_version`, `batch_not_supported`
- `reasons_identity.go` (B): `missing_token`, `invalid_token`, `insufficient_scope`, `policy_unavailable`
- `reasons_extensions.go` (C): `task_not_owned`, `cursor_not_owned`, `invalid_cursor`, `unsafe_resource_uri`
- `reasons_audit.go` (D): `audit_unavailable`

F0 constructors: `RequestTooLarge`, `ParseError`, `InvalidRequest`, `Internal`, `UpstreamUnavailable`, `UpstreamTimeout`, `UpstreamResponseTooLarge`.

## `internal/mcp`

```go
package mcp

type Request struct {
	JSONRPC string
	ID      json.RawMessage
	Method  string
	Params  map[string]json.RawMessage
	Raw     []byte
}

func ParseRequest(b []byte) (*Request, error)
func (r *Request) StringParam(key string) (string, bool)
func (r *Request) Meta() (Meta, error)
func (r *Request) SetParam(key string, v any) error
func (r *Request) Bytes() ([]byte, error)
func (r *Request) IsNotification() bool

type Meta struct {
	ProtocolVersion    string
	ClientCapabilities map[string]json.RawMessage
}

func NameParam(method string) (param string, required bool)

type Response struct {
	HTTPStatus  int
	Header      http.Header
	ContentType string
	Raw         []byte
	Stream      io.ReadCloser
}

func (r *Response) Result() (map[string]json.RawMessage, bool, error)
func (r *Response) SetResultField(key string, v any) error
func (r *Response) Bytes() ([]byte, error)

func WriteError(w http.ResponseWriter, id json.RawMessage, requestID string, err *gwerr.Error)
func WriteResponse(w http.ResponseWriter, resp *Response) error
```

`NameParam` returns `("name", true)` for `tools/call` and `prompts/get`, `("uri", true)` for `resources/read`, `("taskId", true)` for `tasks/get`, `tasks/update` and `tasks/cancel`, and `("", false)` otherwise. `skills/get`, `events/poll` and `*/list` never require `Mcp-Name`.

`Request.Bytes` returns `Raw` when the request is not dirty. CORE-04 depends on that.

## `internal/config`

F0 defines every field. The loader, `Validate`, digest and atomic snapshot land in F0-3. Types compile now so other packages can import `*config.Route`.

Root object: `version`, `listen`, `admin`, `protocol`, `limits`, `auth`, `servers`, `state`, `audit`, `telemetry`, `log`.

```go
type Route struct {
	ID, Path, Resource string
	ScopesSupported    []string
	Upstream           Upstream
	Policy             Policy
	Extensions         Extensions
}
```

`Route.Resource` is the canonical URI. It is not the listen address. Replica 2 may listen on `:8081` while `aud` stays `http://127.0.0.1:8080/mcp`.

`Policy.File`, when set, is an absolute path to a JSON policy document re-read on every authorize. A missing or invalid file is `policy_unavailable` and is denied before upstream.

`Credential.Value` is rejected by validation. Secrets are only `*_env` and `*_file`.

`FieldError` has `Path`, `Message`, `Hint`. `Validate` returns `FieldErrors` with every problem at once.

`config.Duration` marshals as a Go duration string (`"30s"`).

## `internal/pipeline`

```go
package pipeline

type Phase int
const (
	PhaseAuthenticate Phase = 200
	PhaseTransport    Phase = 400
	PhaseAuthorize    Phase = 500
	PhaseExtensions   Phase = 600
)

type TransportHeaders struct {
	ProtocolVersion, Method, Name          string
	HasProtocolVersion, HasMethod, HasName bool
}

type Exchange struct {
	RequestID      string
	TraceID        string
	Received       time.Time
	HTTP           *http.Request
	Route          *config.Route
	Transport      TransportHeaders
	Req            *mcp.Request
	Principal      *identity.Principal
	UpstreamCalled bool
}

func (e *Exchange) Set(key, v any)
func (e *Exchange) Get(key any) (any, bool)

type Stage interface {
	Name() string
	Phase() Phase
	Handle(ctx context.Context, ex *Exchange) error
}

type ResponseHook interface {
	Name() string
	Applies(ex *Exchange) bool
	OnResponse(ctx context.Context, ex *Exchange, resp *mcp.Response) error
}

type Forwarder interface {
	Forward(ctx context.Context, ex *Exchange, buffer bool) (*mcp.Response, error)
}

type ForwarderFunc func(ctx context.Context, ex *Exchange, buffer bool) (*mcp.Response, error)

func NewChain(opts ChainOptions) (*Chain, error)

type ChainOptions struct {
	Stages          []Stage
	Hooks           []ResponseHook
	Forwarder       Forwarder
	Audit           audit.Sink
	Metrics         telemetry.Metrics
	Tracer          telemetry.Tracer
	Logger          *slog.Logger
	MaxRequestBytes func(*config.Route) int64
	ConfigDigest    string
	GatewayVersion  string
}

func (c *Chain) ServeHTTP(w http.ResponseWriter, r *http.Request)

func WithRoute(ctx context.Context, route *config.Route) context.Context
func RouteFromContext(ctx context.Context) (*config.Route, bool)

type AuthenticateStage struct{ Auth identity.Authenticator }
type AuthorizeStage struct{ Authz authz.Authorizer }
type NopStage struct{ N string; P Phase }
type NopHook struct{ N string }
```

Check order inside `ServeHTTP`:

1. Read body with `http.MaxBytesReader` (413 `request_too_large`).
2. PhaseAuthenticate. `Req` is still nil.
3. Parse. 400 on failure.
4. PhaseTransport, PhaseAuthorize, PhaseExtensions.
5. If any hook `Applies`, buffer the upstream response. Otherwise stream.
6. Forwarder. This is the only upstream MCP call.
7. Hooks that apply.
8. Emit one audit event per request, including `rpc_id`, before any bytes go to the client.
9. Write the client response. If `Sink.Write` returned an error, the response is 503 `audit_unavailable` and the original result is not written. A fail_open sink logs the write error and returns nil, so this step writes the original result.

Stages must not POST to the upstream `/mcp`. Readiness must not either.

Buffering rule: a hook that must inspect the body sets `Applies` true. The forwarder then buffers with `limits.max_response_bytes`. SSE and methods no hook cares about stream with flushes. F0 stubs never apply, so CORE-04 streams bytes through.

## `internal/identity`

```go
package identity

type PrincipalType string
const (
	PrincipalUser   PrincipalType = "user"
	PrincipalClient PrincipalType = "client"
)

type Principal struct {
	Issuer, Subject, ClientID string
	Type                      PrincipalType
	Scopes                    []string
	Audience                  []string
	AuthnMethod               string
	TokenID                   string
	IssuedAt, ExpiresAt       time.Time
	Tenant                    string
}

func (p *Principal) Key() string
func (p *Principal) HasScopes(required ...string) bool

type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request, route *config.Route) (*Principal, error)
}

type MetadataHandler interface {
	http.Handler
	PathFor(route *config.Route) string
}
```

`Key` is `base64url(SHA-256(iss \x00 sub \x00 tenant))`.

`jwt.NewAuthenticator(cfg config.Auth) identity.Authenticator` validates compact `at+jwt` against configured issuers and JWKS. When `auth.revocation.introspection_url` is set it then POSTs the token to that RFC 7662 endpoint; `active: false` and introspection errors are `invalid_token` (fail closed). Positive results are cached for at most `auth.revocation.bound`.

`config.Revocation` is:

```go
type Revocation struct {
	IntrospectionURL string   // RFC 7662 endpoint; empty disables
	Bound            Duration // max cache of an active result
	ClientID         string
	ClientSecretEnv  string
	ClientSecretFile string
}
```

`ClientID` and the secret references were added for AUTHZ-06 (`client_secret_basic`). That is a contract change on the existing struct.

`resourcemeta.NewHandler(routes []config.Route, auth config.Auth) identity.MetadataHandler` is a 404 until workstream B replaces it. `PathFor` is `"/.well-known/oauth-protected-resource" + route.Path`.

## `internal/authz`

```go
package authz

type Operation struct{ RouteID, Method, Name string }

type Authorizer interface {
	Authorize(ctx context.Context, p *identity.Principal, op Operation, route *config.Route) error
}

func NewScopeAuthorizer(cfg config.Config) Authorizer
```

Nil principal becomes 401 `missing_token`. Missing scope becomes 403 `insufficient_scope`. Errors deny. F0 allows every request.

## `internal/proxy`

```go
package proxy

type CredentialSource interface {
	Name() string
	Apply(ctx context.Context, out *http.Request, p *identity.Principal) error
}

func NewNone() CredentialSource
func NewForwarder(route *config.Route, cred CredentialSource, opts ForwarderOptions) (pipeline.Forwarder, error)

type ForwarderOptions struct {
	Timeout          config.Duration
	MaxResponseBytes int64
}
```

Inbound `Authorization`, `Cookie` and `Proxy-Authorization` are stripped before `Apply`. `Apply` must not read inbound headers.

`upstreamcred.New(cred config.Credential) (proxy.CredentialSource, error)` returns `none` for every known type until workstream B implements `static` and `oauth_client_credentials`.

The F0-4 forwarder is a stub that returns `upstream_unavailable`. F0-5 replaces the body of `NewForwarder`.

## Extensions

```go
package tasks

type Ownership struct {
	RouteID, TaskID, PrincipalKey string
	CreatedAt, ExpiresAt          time.Time
}
var ErrNotFound = errors.New("task ownership not found")

type Store interface {
	Put(ctx context.Context, o Ownership) error
	Get(ctx context.Context, routeID, taskID string) (Ownership, error)
	Delete(ctx context.Context, routeID, taskID string) error
	Close() error
}
func NewMemoryStore(maxEntries int, now func() time.Time) Store
func NewGuard(store Store) pipeline.Stage
func NewRecorder(store Store, maxTTL time.Duration) pipeline.ResponseHook
```

```go
package events

type Binding struct{ RouteID, PrincipalKey, EventName string }
var (
	ErrCursorForeign   = errors.New("cursor bound to another principal")
	ErrCursorMalformed = errors.New("cursor malformed or forged")
	ErrCursorExpired   = errors.New("cursor expired")
)
type Sealer interface {
	Seal(b Binding, upstreamCursor string) (string, error)
	Open(b Binding, sealed string) (string, error)
}
type KeyRing struct{ /* active kid + verification keys */ }
func ParseKeyRing(spec string) (*KeyRing, error)
func NewHMACSealer(ring *KeyRing, ttl time.Duration, now func() time.Time) Sealer
func NewOpenStage(s Sealer) pipeline.Stage
func NewSealHook(s Sealer) pipeline.ResponseHook
```

```go
package skills
func CheckResourceURI(uri string) error
func NewURIGuard() pipeline.Stage
```

```go
package protocol
func NewTransportStage(cfg config.Protocol) pipeline.Stage
func NewDiscoverFilter(route *config.Route) pipeline.ResponseHook
```

F0 stubs pass through. Workstream C must not rewrite task IDs.

## `internal/audit`

```go
package audit

type Outcome string
const (
	OutcomeAllow Outcome = "allow"
	OutcomeDeny  Outcome = "deny"
	OutcomeError Outcome = "error"
)

type Event struct {
	Time            time.Time
	RequestID       string
	RPCID           string
	TraceID         string
	Route           string
	Method          string
	Name            string
	PrincipalKey    string
	Subject         string
	ClientID        string
	PrincipalType   string
	Outcome         Outcome
	Reason          string
	Stage           string
	HTTPStatus      int
	RPCCode         int
	UpstreamCalled  bool
	UpstreamStatus  int
	DurationMS      float64
	ProtocolVersion string
	GatewayVersion  string
	ConfigDigest    string
}

type Sink interface {
	Write(ctx context.Context, e Event) error
	Close() error
}
type Reader interface {
	Recent(limit int, filter Filter) []Event
}
type Filter struct{ Outcome Outcome; Reason, Route string }

func NewStdoutSink(w io.Writer) *StdoutSink
func New(cfg config.Audit, w io.Writer) (Sink, error)
```

`New` tees every sanitized event to an in-memory ring (`DefaultRingCapacity`, 1024) that implements `Reader`, and to a JSONL file (`cfg.Sink == "file"`) or stdout (`NewStdoutSink`). `on_failure` `fail_open` logs a write error and returns nil. `fail_closed` returns the error. The returned value implements `Sink` and `Reader`.

Never put tokens, headers, bodies, arguments or cursors in an event. `Name` is truncated to 256 bytes. `RPCID` is truncated to 128 bytes. JWT-shaped strings are stripped before write.

## `internal/telemetry`

```go
package telemetry

type Counter interface{ Add(delta float64, labelValues ...string) }
type Histogram interface{ Observe(v float64, labelValues ...string) }
type Metrics interface {
	Counter(name, help string, labelNames ...string) Counter
	Histogram(name, help string, buckets []float64, labelNames ...string) Histogram
	Handler() http.Handler
}
type Span interface{ SetAttr(k string, v any); End(err error) }
type Tracer interface{ Start(ctx context.Context, name string) (context.Context, Span) }

func NewLogger(cfg config.Log) *slog.Logger
func New(cfg config.Telemetry) (Metrics, Tracer)
func Noop() (Metrics, Tracer)
```

`New` returns a stdlib Prometheus text registry when `telemetry.metrics` is true and no-op metrics otherwise. The registry pre-registers `emgp_requests_total`, `emgp_request_duration_seconds`, `emgp_upstream_duration_seconds`, `emgp_jwks_refresh_total` and `emgp_audit_write_failures_total`. The tracer propagates W3C `traceparent` when `telemetry.tracing` is `w3c` or empty. `Noop` remains for tests.

## `internal/server`

```go
type Gateway interface {
	Handler() http.Handler
	Close() error
	MetricsHandler() http.Handler
	AuditReader() audit.Reader
}
```

`AuditReader` returns the in-memory ring, or nil when the process sink does not implement `audit.Reader`. The admin listener calls it on each request so a reload uses the new ring.

`/admin/v1/*` is only on the admin listener. A loopback TCP peer (`RemoteAddr`) is allowed. `Host` is untrusted and does not grant access. Any other peer needs `admin.token_env` and TLS, then `Authorization: Bearer` matching that env var. The check is `withAdminGuard`. Handlers in `internal/admin` do not repeat it. A rejected call is plain text, 403 or 401.

## `internal/admin`

JSON only. This package does not serve HTML, and `internal/admin/ui/` is out of scope.

`GET /admin/v1/status` returns:

```json
{
  "version": "dev",
  "commit": "unknown",
  "started_at": "2026-12-06T18:00:00Z",
  "config_digest": "<sha256>",
  "routes": [{
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "upstream": {"origin": "http://127.0.0.1:8091", "reachable": true},
    "extensions": ["tasks", "events"]
  }],
  "auth": {
    "issuers": [{
      "issuer": "http://127.0.0.1:8092/as",
      "jwks_fetched_at": "",
      "key_ids": []
    }]
  }
}
```

`started_at` is RFC3339. `extensions` lists enabled route extensions in the order tasks, skills, ui, events. An enabled flag that is false is omitted. `upstream.origin` is scheme and host, with no userinfo. Reachability is a TCP dial, the same class of check as `/readyz`, and it does not POST to upstream `/mcp`. `last_error` is `tcp dial failed` when the dial fails and is omitted when the dial succeeds. `auth.issuers` is `auth.authorization_servers` in config order. `jwks_fetched_at` is an empty string and `key_ids` is an empty array until workstream B records a JWKS fetch. The response has no credentials, headers, or env values.

`GET /admin/v1/audit?limit=100&outcome=deny&reason=&route=` returns:

```json
{"events": []}
```

`events` are `audit.Event` records, newest first. They are the sanitized ring entries and contain no tokens, headers, bodies, arguments, or cursors. `limit` defaults to 100. A value above 1000 is capped at 1000. `outcome` is `allow`, `deny`, `error`, or omitted. `reason` and `route` are exact matches and at most 256 characters. An empty filter field does not filter. A bad query is HTTP 400:

```json
{"error":"invalid_query","message":"...","hint":"..."}
```

A nil `AuditReader` returns an empty `events` array and HTTP 200.

`GET /admin/v1/conformance` returns the JSON file at `admin.conformance_report_path` as the response body. HTTP 404 when the path is empty or the file is missing:

```json
{"error":"not_found","message":"...","hint":"..."}
```

The body does not include the filesystem path, a token, or the operating-system error text. Before writing, the handler removes JWT-shaped strings, bearer tokens, and the values of secret-named fields (`authorization`, `access_token`, `refresh_token`, `id_token`, `token`, `client_secret`, `password`, `secret`, `api_key`, `apikey`, `private_key`). A file larger than 4 MiB is HTTP 413. Bytes that are not one JSON value are HTTP 500, and none of the file is copied into the response. Both use the same `error` / `message` / `hint` object.

Any method other than GET on these three routes is HTTP 405 with an empty body. `POST /admin/v1/reload` stays `{"ok":true}` and is served by `internal/server`. `/healthz`, `/readyz`, and `/metrics` stay on that mux too.

## `internal/app/wire.go`

`app.New(cfg *config.Config) (*App, error)` calls, in order:

1. `telemetry.NewLogger`, `telemetry.New`, `audit.New`
2. `jwt.NewAuthenticator`, `authz.NewScopeAuthorizer`, `resourcemeta.NewHandler`
3. `tasks.NewMemoryStore`, `tasks.NewGuard`, `tasks.NewRecorder`
4. `events.ParseKeyRing`, `events.NewHMACSealer`, `events.NewOpenStage`, `events.NewSealHook`
5. `skills.NewURIGuard`, `protocol.NewTransportStage`
6. Per route: `upstreamcred.New`, `proxy.NewForwarder`, `protocol.NewDiscoverFilter`, `pipeline.NewChain`

Further edits to this file still need a contract-change pull request. D-1 wires `audit.New` here.

`func (a *App) AuditReader() audit.Reader` type-asserts `a.Audit`. `audit.New` returns a `Sink` that also implements `Reader`. A sink that does not implement `Reader` yields nil. `wire.go` does not store a second field.

## Hard rules the contract encodes

1. Never rewrite task IDs.
2. Stages never call the upstream MCP server. Nothing on the request path or in `/readyz` POSTs to the upstream `/mcp`.
3. `Mcp-Name` is required only for `tools/call`, `prompts/get`, `resources/read` and `tasks/get|update|cancel`.
4. The canonical resource URI comes from config, not the listen address.

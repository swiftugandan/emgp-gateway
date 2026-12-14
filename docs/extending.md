# Extending the gateway

How to add a stage, a response hook or a credential source. At M1 the constructors in `internal/app/wire.go` already call the packages that exist. Replacing a stub body still happens in your package. Adding a new constructor call is a `contract-change` pull request, because it edits `wire.go`.

Stages must not call the upstream MCP server. Only `proxy.Forwarder` does.

## Stage

Implement `pipeline.Stage` in your package:

```go
type Stage interface {
	Name() string
	Phase() Phase
	Handle(ctx context.Context, ex *Exchange) error
}
```

Phases: 200 authenticate, 400 transport, 500 authorize, 600 extensions. `Handle` must not call the upstream MCP server. Return a `*gwerr.Error` to reject. `ex.Req` is nil during authenticate.

The URI guard is a complete phase-600 example. It lives in `internal/ext/skills`. It runs on `resources/read` and `skills/get`, reads `params.uri`, and returns `unsafe_resource_uri` when the URI is unsafe. Nothing goes upstream on a deny.

```go
func NewURIGuard() pipeline.Stage { return uriGuard{} }

func (uriGuard) Name() string          { return "skills.uri_guard" }
func (uriGuard) Phase() pipeline.Phase { return pipeline.PhaseExtensions }

func (uriGuard) Handle(_ context.Context, ex *pipeline.Exchange) error {
	if ex == nil || ex.Req == nil {
		return nil
	}
	switch ex.Req.Method {
	case "resources/read", "skills/get":
	default:
		return nil
	}
	uri, ok := ex.Req.StringParam("uri")
	if !ok {
		return nil
	}
	return CheckResourceURI(uri)
}
```

`wire.go` already calls `skills.NewURIGuard()`. Change the check in `internal/ext/skills`. Do not edit `wire.go` for that.

## Response hook

Implement `pipeline.ResponseHook`:

```go
type ResponseHook interface {
	Name() string
	Applies(ex *Exchange) bool
	OnResponse(ctx context.Context, ex *Exchange, resp *mcp.Response) error
}
```

`Applies` tells the forwarder whether to buffer JSON. Return false for methods you do not inspect so those bodies can stream. JSON bodies are buffered, with `limits.max_response_bytes` as the cap, only when some hook's `Applies` is true. `text/event-stream` is never fully buffered: the forwarder always sets `resp.Stream`, and a hook that still applies can wrap that stream.

The discover filter is a complete example. It lives in `internal/protocol`. `Applies` is true only for `server/discover`. `OnResponse` keeps Tasks, Skills, UI and Events (poll) when the route enables them, and strips the rest.

```go
func (f *discoverFilter) Applies(ex *pipeline.Exchange) bool {
	return ex != nil && ex.Req != nil && ex.Req.Method == "server/discover"
}
```

MCP Apps have no transformer. `internal/ext/apps` tests fail if a hook applies to `tools/list` or `resources/read` and rewrites `_meta.ui`, `ui://` URIs, MIME type, HTML bytes or CSP metadata.

## Credential source

Implement `proxy.CredentialSource`:

```go
type CredentialSource interface {
	Name() string
	Apply(ctx context.Context, out *http.Request, p *identity.Principal) error
}
```

Inbound `Authorization`, `Cookie` and `Proxy-Authorization` are already stripped. Never copy them from the inbound request. Never read inbound headers.

`upstreamcred.New` already builds `none`, `static` and `oauth_client_credentials` from config. The static source reads `value_env` or `value_file` at apply time and sets one outbound header:

```go
func (s *staticSource) Apply(_ context.Context, out *http.Request, _ *identity.Principal) error {
	if out == nil {
		return fmt.Errorf("upstreamcred: nil request")
	}
	v, err := secretValue(s.valueEnv, s.valueFile)
	if err != nil {
		return err
	}
	out.Header.Set(s.header, s.prefix+v)
	return nil
}
```

A fourth type needs a `contract-change` pull request: a new `Credential.Type`, validation in `internal/config/validate_<area>.go`, a constructor in `upstreamcred.New`, and docs in the owner block of [config.md](config.md).

## Errors

Add a constructor in `internal/gwerr/reasons_<area>.go` and document it in [errors.md](errors.md) in the `<!-- owner: … -->` block for your workstream. `mcp.WriteError` writes `reason`, `hint`, `docs` and `retryable` into `error.data`. Do not invent a JSON-RPC envelope.

## Conformance

Edit only `conformance/expect.d/<ws>.txt`. Remove the ID from `pending.txt` when the test should PASS. `pending.txt` is empty at M1. Do not edit `third_party/emgp-conformance/`.

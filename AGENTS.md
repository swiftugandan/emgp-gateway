# Agent notes for emgp-gateway

This file is for people and coding agents working in this repository.

## Four hard rules

1. Never rewrite task IDs. TASK-01 checks that the fixture's last `Mcp-Name` equals the task ID the client saw.
2. Stages never call the upstream MCP server. Nothing on the request path or in `/readyz` POSTs to the upstream `/mcp`. Upstream readiness is TCP-only.
3. `Mcp-Name` is required only for `tools/call` and `prompts/get` (`params.name`), `resources/read` (`params.uri`) and `tasks/get|update|cancel` (`params.taskId`). Never require it for `skills/get`, `events/poll` or `*/list`.
4. The canonical resource URI comes from config (`servers[].resource`), not the listen address.

## Never merge

Do not merge pull requests. Do not push to `main`. Do not create tags or releases. Do not delete branches you did not create. Swift approves every merge into `main`.

## Contract changes

Changing a signature in `docs/contract.md`, `internal/app/wire.go` or a config struct needs its own small pull request labelled `contract-change`. Workstreams replace stub bodies in their own packages and do not edit `wire.go`.

## Commands

```sh
make build
make test
make lint
make fuzz-smoke
make conformance
make conformance ONLY=CORE-17
make dev
```

`go test ./...` at the repo root does not include `third_party/emgp-conformance/` (it is a separate module). Do not edit that directory.

### Fuzz

`make fuzz-smoke` runs 20s each on:

- `./internal/mcp` `FuzzParseRequest`
- `./internal/config` `FuzzLoadConfig`
- `./internal/protocol` `FuzzTransportHeaders`
- `./internal/identity/jwt` `FuzzParseJWT`
- `./internal/identity/jwks` `FuzzParseJWKS`

These targets exist and are not in `make fuzz-smoke`:

```sh
go test ./internal/ext/events -fuzz=FuzzOpenCursor -fuzztime=20s
go test ./internal/ext/skills -fuzz=FuzzCheckResourceURI -fuzztime=20s
```

## How to run one conformance test

```sh
make conformance ONLY=CORE-17
```

That builds both binaries, starts fixture, authority and gateway on loopback (`REPLICAS` defaults to 2, so a second gateway listens on `127.0.0.1:8081`), mints tokens, runs that ID, then the gate with `--only CORE-17` and `--audit artifacts/audit.jsonl`.

The ledger is `conformance/expect.d/`. Edit only your workstream file. `pending.txt` is empty at M1. The gate is `tools/conformance-gate`.

## Error reasons

Every rejection is a `gwerr.Error` with `reason`, `hint`, `docs` and `retryable`. The catalog is [docs/errors.md](docs/errors.md). Add a constructor in `internal/gwerr/reasons_<area>.go` and document it in the matching `<!-- owner: … -->` block. Do not invent a JSON-RPC envelope.

| Reason | Owner |
|---|---|
| `request_too_large`, `parse_error`, `invalid_request`, `internal_error`, `upstream_unavailable`, `upstream_timeout`, `upstream_response_too_large` | F0 |
| `header_missing`, `header_mismatch`, `unsupported_protocol_version`, `batch_not_supported` | A |
| `missing_token`, `invalid_token`, `insufficient_scope`, `policy_unavailable` | B |
| `task_not_owned`, `cursor_not_owned`, `invalid_cursor`, `unsafe_resource_uri` | C |
| `audit_unavailable` | D |

## Package map

| Path | What it is | Owner |
|---|---|---|
| `cmd/emgp-gateway` | CLI: `serve`, `validate`, `status`, `doctor`, `keys gen`, `version` | F0 / D |
| `internal/app` | Wiring (`wire.go`) | F0 |
| `internal/config` | Load, defaults, validate, secret refs | F0; each WS adds `validate_<area>.go` |
| `internal/server` | Listeners, `/healthz`, `/readyz`, reload | F0 |
| `internal/pipeline` | `Exchange`, `Stage`, `ResponseHook`, `Phase`, `Chain` | F0 |
| `internal/mcp` | JSON-RPC envelope, `_meta`, `Mcp-Name` rules | F0 |
| `internal/gwerr` | Error type, RPC codes, reason catalog | F0; WS add `reasons_<area>.go` |
| `internal/proxy` | Forwarder, header policy, `CredentialSource` | F0 |
| `internal/protocol` | Transport headers, `server/discover` filter | A |
| `internal/identity` | `Principal`, `Authenticator` | F0 types |
| `internal/identity/jwt` | Compact JWS (RS256, ES256) | B |
| `internal/identity/jwks` | JWKS fetch and cache | B |
| `internal/identity/resourcemeta` | RFC 9728 + `WWW-Authenticate` | B |
| `internal/authz` | Scope policy | B |
| `internal/upstreamcred` | `none`, `static`, `oauth_client_credentials` | B |
| `internal/ext/tasks` | Ownership store, guard, record hook | C |
| `internal/ext/events` | HMAC cursor sealer and key ring | C |
| `internal/ext/skills` | Resource URI guard | C |
| `internal/ext/apps` | MCP Apps fidelity tests (no transform) | C |
| `internal/audit` | Event, sink, file/JSONL, ring | F0 / D |
| `internal/telemetry` | `slog`, Prometheus text registry, `traceparent` | F0 / D |
| `internal/admin` | Read-only JSON API v1 | D |
| `internal/testutil` | Fake upstream, fake authenticator | F0 |
| `tools/conformance-gate` | Report checker used by CI | F0 |
| `conformance/` | Harness, `gateway.ci.json`, `expect.d/` | F0; each WS edits its ledger file |
| `third_party/emgp-conformance/` | Vendored suite v0.3.0, MIT, read-only | F0 |
| `internal/admin/ui` | Admin web page | E (not in this tree; out of scope until after M1) |

Optional OpenTelemetry export belongs in a separate module under `contrib/`. That directory is not in this tree.

Read `docs/contract.md` and `docs/architecture.md` before writing code. Config fields are documented in `docs/config.md`.

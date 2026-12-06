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

`go test ./...` at the repo root does not include `third_party/emgp-conformance/` (it is a separate module).

## How to run one conformance test

```sh
make conformance ONLY=CORE-17
```

That builds both binaries, starts fixture, authority and gateway on loopback, mints tokens, runs that ID, then the gate.

## Package map

| Path | Owner after F0 |
|---|---|
| `cmd/emgp-gateway`, `internal/app`, `internal/config`, `internal/server`, `internal/pipeline`, `internal/mcp`, `internal/gwerr`, `internal/proxy`, `internal/identity` (types), `internal/audit`, `internal/telemetry`, `internal/testutil` | F0 |
| `internal/protocol` | A |
| `internal/identity/jwt`, `internal/identity/jwks`, `internal/identity/resourcemeta`, `internal/authz`, `internal/upstreamcred` | B |
| `internal/ext/tasks`, `internal/ext/events`, `internal/ext/skills` | C |
| `internal/admin`, `contrib/otel` | D |
| `internal/admin/ui` | E (out of scope until after M1) |

Read `docs/contract.md` and `docs/architecture.md` before writing code.

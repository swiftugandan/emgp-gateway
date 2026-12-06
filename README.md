# emgp-gateway

[![CI](https://github.com/swiftugandan/emgp-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/swiftugandan/emgp-gateway/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/swiftugandan/emgp-gateway/badge)](https://scorecard.dev/viewer/?uri=github.com/swiftugandan/emgp-gateway)

Go MCP gateway. It sits between MCP clients and an upstream MCP server and enforces authentication, authorization and transport rules on the way through.

**Status: Foundation (F0).** The binary runs, `make conformance` is the acceptance gate, and workstreams A–D can code against `docs/contract.md`. This is pre-1.0.

## Conformance

Passes the **13 Foundation tests** of EMGP conformance suite v0.3.0 (MCP baseline `2026-07-28`). The M1 target is the **37 runnable tests**; 14 planned tests are not yet automated by the suite. The suite is not a certification authority. This project is **not** "EMGP certified" and is **not** "fully conformant".

The suite is vendored unmodified in [`third_party/emgp-conformance/`](third_party/emgp-conformance/) (MIT).

## Quickstart

### Docker Compose

Needs Docker with Compose v2. From a clean clone:

```sh
git clone https://github.com/swiftugandan/emgp-gateway
cd emgp-gateway
docker compose -f deploy/compose.yaml up
```

That builds the gateway and the vendored conformance suite, starts the fixture and the non-production test authority in the gateway's network namespace, and prints a ready-to-paste MCP client config. Secrets are generated when the stack starts. They are not in this repository. [deploy/README.md](deploy/README.md) explains why fixture, authority and the printer share that namespace.

This command does not run the conformance suite. The project is **not** "EMGP certified" and is **not** "fully conformant".

### From source

Needs Go 1.22+, `bash`, `openssl`, `curl` and `python3`.

```sh
git clone https://github.com/swiftugandan/emgp-gateway
cd emgp-gateway
make build
make test
make conformance
```

`make conformance` builds the gateway and the suite runner, starts the fixture and test authority on loopback, starts the gateway on `127.0.0.1:8080`, mints short-lived tokens, runs the suite, then `tools/conformance-gate`. The gate checks the ledger. With `--audit artifacts/audit.jsonl` it also requires each denial id already in the ledger to have one matching deny event, and it rejects a JWT-shaped string in that file.

One test:

```sh
make conformance ONLY=CORE-02
```

Local processes without the suite:

```sh
make dev
# gateway :8080  fixture :8091  authority :8092
./bin/emgp-gateway validate -c conformance/gateway.ci.json
```

## Design

- Go standard library only in the core. Optional integrations live under `contrib/`.
- One linear request pipeline. Stages never call the upstream. `/readyz` is TCP-only.
- Machine-readable errors (`reason`, `hint`, `docs`, `retryable`).
- Strict JSON config. Secrets only by environment or file reference.

See [docs/architecture.md](docs/architecture.md), [docs/contract.md](docs/contract.md), [docs/auth.md](docs/auth.md) and [AGENTS.md](AGENTS.md).

## Operations

- [docs/deployment.md](docs/deployment.md): binary, container, Kubernetes, TLS termination, secrets by reference
- [docs/extending.md](docs/extending.md): adding a Stage, response hook or CredentialSource
- [docs/observability.md](docs/observability.md): logs, metrics, traces, audit

## Commands

| Command | What it does |
|---|---|
| `make build` | Static `bin/emgp-gateway` |
| `make test` | `go test -race ./...` |
| `make lint` | gofmt, vet, golangci-lint |
| `make fuzz-smoke` | 20s fuzz on parsers |
| `make conformance` | Full suite + gate |
| `make dev` | Fixture + authority + gateway on loopback |
| `make release-snapshot` | Local goreleaser snapshot (no sign, no publish) |

## CLI

| Command | What it does |
|---|---|
| `emgp-gateway serve -c FILE` | Load FILE and serve |
| `emgp-gateway validate -c FILE` | Print every config error with its JSON path and a hint |
| `emgp-gateway status -c FILE [--json]` | Table of version, digest, listen, admin and routes. Colour is used only when stdout is a TTY, and never with `--json`. Prefers live `GET /admin/v1/status` when the admin listener is reachable; otherwise prints the config file and marks the output as not live. JWKS fetch times are shown only when the admin API reports them. |
| `emgp-gateway doctor -c FILE` | PASS / FAIL / SKIP checks (config, listen/admin, token+TLS when admin is not loopback, upstream TCP, audit path, admin `/healthz` and `/readyz` when reachable). Exit 1 if any check fails. |
| `emgp-gateway keys gen` | Print a cursor key ring (`kid:base64`) |
| `emgp-gateway version` | Print version and commit |

`doctor` never POSTs to upstream `/mcp`. Upstream reachability is a TCP dial, the same class of check as `/readyz`. `status` and `doctor` need `-c FILE`. A missing config is a non-zero exit.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). Commits need a DCO sign-off (`git commit -s`). Every change goes through a pull request into `main`. Do not merge, do not push to `main`. Follow the [Code of Conduct](CODE_OF_CONDUCT.md). To report a security problem, see [SECURITY.md](SECURITY.md).

## Licence

Copyright 2026 Swift Ugandan. Licensed under the [Apache License, Version 2.0](LICENSE).

The vendored conformance suite in `third_party/emgp-conformance/` is Copyright (c) 2026 EMGP project contributors and is licensed under the MIT License. See [NOTICE](NOTICE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

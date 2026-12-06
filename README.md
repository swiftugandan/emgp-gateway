# emgp-gateway

[![CI](https://github.com/swiftugandan/emgp-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/swiftugandan/emgp-gateway/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/swiftugandan/emgp-gateway/badge)](https://scorecard.dev/viewer/?uri=github.com/swiftugandan/emgp-gateway)

Go MCP gateway. It sits between MCP clients and an upstream MCP server and enforces authentication, authorization and transport rules on the way through.

**Status: pre-1.0.** The binary, Compose quickstart and `make conformance` gate exist on `main`. No tagged release has been published.

## Conformance

Passes the 37 runnable tests of EMGP conformance suite v0.3.0; 14 planned tests are not yet automated by the suite; not a certification.

The suite is not a certification authority. This project is **not** "EMGP certified" and is **not** "fully conformant". Five of those 37 (`AUTHN-00`, `AUTHZ-CC-02`, `AUTHZ-EMA-02`, `AUTHZ-EMA-04`, `AUTHZ-EMA-05`) only exercise the suite's test authority.

The suite is vendored unmodified in [`third_party/emgp-conformance/`](third_party/emgp-conformance/) (MIT). The ledger is `conformance/expect.d/` (37 IDs, empty `pending.txt`).

## Quickstart

### Docker Compose

Needs Docker with Compose v2. From a clean clone:

```sh
git clone https://github.com/swiftugandan/emgp-gateway
cd emgp-gateway
docker compose -f deploy/compose.yaml up
```

That builds the gateway and the vendored conformance suite, starts the fixture and the non-production test authority in the gateway's network namespace, and prints a ready-to-paste MCP client config. Secrets are generated when the stack starts. They are not in this repository. [deploy/README.md](deploy/README.md) explains why fixture, authority and the printer share that namespace.

This command does not run the conformance suite. The compose authority is a loopback test fixture. Use it for local testing only.

### From source

Needs Go 1.22+, `bash`, `openssl`, `curl` and `python3`.

```sh
git clone https://github.com/swiftugandan/emgp-gateway
cd emgp-gateway
make build
make test
make conformance
```

`make conformance` builds the gateway and the suite runner, starts the fixture on `127.0.0.1:8091`, the authority on `127.0.0.1:8092`, and the gateway on `127.0.0.1:8080` (plus `127.0.0.1:8081` because `REPLICAS` defaults to 2), mints short-lived tokens, runs the suite, then `tools/conformance-gate`. The gate checks the ledger. It also passes `--audit artifacts/audit.jsonl`, which requires each denial id already in the ledger to have one matching deny event, and rejects a JWT-shaped string in that file.

One test:

```sh
make conformance ONLY=CORE-17
```

Local processes without the suite:

```sh
make dev
# gateway :8080  fixture :8091  authority :8092  admin :9090
./bin/emgp-gateway validate -c conformance/gateway.ci.json
```

## Design

- Go standard library only in the core. Optional integrations belong in separate modules under `contrib/`. That directory is not in this tree.
- One linear request pipeline. Stages never call the upstream. `/readyz` is TCP-only.
- Machine-readable errors (`reason`, `hint`, `docs`, `retryable`).
- Strict JSON config. Secrets only by environment or file reference.

See [docs/architecture.md](docs/architecture.md), [docs/contract.md](docs/contract.md), [docs/auth.md](docs/auth.md) and [AGENTS.md](AGENTS.md).

## Docs

| Document | Contents |
|---|---|
| [docs/architecture.md](docs/architecture.md) | Pipeline, listeners, dependency rule |
| [docs/contract.md](docs/contract.md) | Go interfaces |
| [docs/config.md](docs/config.md) | Config schema |
| [docs/errors.md](docs/errors.md) | `gwerr` reasons |
| [docs/auth.md](docs/auth.md) | Resource-server auth |
| [docs/extensions.md](docs/extensions.md) | Tasks, skills, events, MCP Apps |
| [docs/deployment.md](docs/deployment.md) | Binary, container, Compose, Kubernetes |
| [docs/extending.md](docs/extending.md) | Adding a Stage, Hook or CredentialSource |
| [docs/observability.md](docs/observability.md) | Logs, metrics, traces, audit |
| [docs/adr/](docs/adr/) | Architecture decisions |
| [llms.txt](llms.txt) | Short index for agents |

## Commands

| Command | What it does |
|---|---|
| `make build` | Static `bin/emgp-gateway` |
| `make test` | `go test -race ./...` |
| `make lint` | gofmt, vet, golangci-lint |
| `make fuzz-smoke` | 20s fuzz on parsers in the Makefile |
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

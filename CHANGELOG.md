# Changelog

All notable changes to this project are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Goreleaser snapshot with SPDX SBOMs, a distroless multi-arch image, and keyless cosign on tag releases only.
- Docker Compose quickstart (`deploy/compose.yaml`) with a shared network namespace, and a non-root Kubernetes sketch (`deploy/k8s/`).
- Go interface contract (`docs/contract.md`, `internal/app/wire.go`, package types).
- Config loader, proxy core, HTTP server, CLI (`serve`, `validate`, `status`, `doctor`, `keys gen`, `version`).
- `emgp-gateway status -c FILE [--json]` prints a TTY table (colour on a TTY, never with `--json`) and prefers live `GET /admin/v1/status` when the admin listener is reachable.
- `emgp-gateway doctor -c FILE` prints PASS/FAIL/SKIP checks with hints and exits 1 if any check fails.
- Vendored EMGP conformance suite v0.3.0 integrity check and `make conformance` harness.
- Foundation ledger: 13 suite tests in `conformance/expect.d/f0.txt`.
- Workstream A, B and C ledgers. `conformance/expect.d/pending.txt` is empty. The gate expects 37 PASS and 14 SKIP.
- MCP client examples in `examples/clients/` for Claude Desktop, Cursor, VS Code, Codex CLI and MCP Inspector.
- Deployment, extending and observability docs (`docs/deployment.md`, `docs/extending.md`, `docs/observability.md`).

### Changed

- README, AGENTS.md and llms.txt match `main` at M1: 37 runnable tests of EMGP conformance suite v0.3.0, package map, error reasons, and `make conformance ONLY=<ID>`.
- ADRs 0001 through 0011 marked accepted. Decisions are unchanged.

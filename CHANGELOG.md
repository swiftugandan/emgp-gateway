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
- Deployment, extending and observability docs (`docs/deployment.md`, `docs/extending.md`, `docs/observability.md`).

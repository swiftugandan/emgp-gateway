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
- Vendored EMGP conformance suite v0.3.0 integrity check and `make conformance` harness.
- Foundation ledger: 13 suite tests in `conformance/expect.d/f0.txt`.

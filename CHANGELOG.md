# Changelog

All notable changes to this project are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0-rc.1] - 2026-12-06

First M1 release candidate. `make conformance` is 37 PASS, 0 pending, 14 SKIP against EMGP suite v0.3.0. This is not a certification. See [docs/releases/v0.1.0-rc.1.md](docs/releases/v0.1.0-rc.1.md).

### Added

#### Foundation (F0)

- Repo skeleton, OSS files, architecture docs and draft ADRs 0001 through 0011 (#7, #8; #47).
- Strict JSON config, contract packages, proxy core, listeners, CLI stubs, vendored suite v0.3.0, `make conformance` harness and CI (#9 through #15; #47, #48).

#### Protocol (A)

- `MCP-Protocol-Version` and `Mcp-Method` validation (#16, #52).
- `Mcp-Name` only for `tools/call`, `prompts/get`, `resources/read` and `tasks/get|update|cancel` (#17, #53).
- `server/discover` filter for mediated extensions (#18, #54).
- Two-replica harness by default (#19, #55).
- `FuzzTransportHeaders` corpus and protocol error docs (#20, #56).

#### Identity (B)

- Stdlib JWS/JWT verifier and JWKS cache (#21, #51).
- Authenticator, RFC 9728 metadata and `WWW-Authenticate` (#22, #60).
- Per-operation scope authorizer (#23, #61).
- Upstream credentials: `static` and `oauth_client_credentials` (#24, #63).
- Resource-server guide and IdP outlines (#25, #64).

#### Extensions (C)

- Skill/resource URI guard (#26, #49).
- Task ownership store, guard and recorder (#27, #50).
- Sealed event cursors with an HMAC key ring (#28, #57).
- MCP Apps fidelity regression tests (#29, #58).
- TASK-02 and EVENT-02 in the C ledger (#30, #78).
- Extension isolation docs (#31, #59).

#### Operability (D)

- File and ring-buffer audit sinks with `fail_closed` / `fail_open` (#32, #65).
- Conformance-gate `--audit` for denial events (#33, #68).
- Read-only admin JSON API v1; loopback is the TCP peer, not `Host` (#34, #69).
- `status` table and `doctor` (#35, #70).
- Prometheus registry and W3C `traceparent` (#36, #62).
- Compose quickstart with a shared network namespace, and a non-root Kubernetes sketch (#37, #66).
- MCP client examples in `examples/clients/` for Claude Desktop, Cursor, VS Code, Codex CLI and MCP Inspector (#37, #81).
- Deployment, extending and observability docs (`docs/deployment.md`, `docs/extending.md`, `docs/observability.md`) (#39, #82).
- Goreleaser snapshot, SPDX SBOMs, distroless multi-arch image, and keyless cosign on tag releases only (#38, #67).

### Changed

- README, AGENTS.md and llms.txt match `main` at M1: 37 runnable tests of EMGP conformance suite v0.3.0, package map, error reasons, and `make conformance ONLY=<ID>` (#41, #79).
- ADRs 0001 through 0011 marked accepted. Decisions are unchanged (#8, #79).

[Unreleased]: https://github.com/swiftugandan/emgp-gateway/compare/v0.1.0-rc.1...HEAD
[0.1.0-rc.1]: https://github.com/swiftugandan/emgp-gateway/releases/tag/v0.1.0-rc.1

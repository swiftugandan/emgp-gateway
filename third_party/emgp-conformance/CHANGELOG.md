# Changelog

## Unreleased

### Added
- Executable ROUTE-02: fixture tool `unsafe_write` applies a side effect and drops the connection; the gateway must not replay that non-idempotent call.
- Conditional OBS-03 and OPS-01 using harness-provided hook executables (audit sink fail/restore, invalid config reload). Missing hooks are `SKIP`, never `PASS`.
- Executable CORE-11: fixture tool `header_probe` advertises `x-mcp-header` `Region`; unapproved, hop-by-hop and session headers must not reach upstream, and a disagreeing `Mcp-Param-Region` must not override the argument.
- Conditional AUTHZ-03 using harness-provided policy-unavailable/restore executables. Denied requests must not reach the upstream fixture.
- Conditional AUTHZ-06: the test authority exposes RFC 7009 revocation and RFC 7662 introspection; a revoked access token must be denied within `expectations.revocation_bound`.
- Executable CORE-07: fixture tool `stream_sse` emits a deterministic SSE stream; the runner checks framing, heartbeat forwarding, cancellation propagation and write backpressure.
- Executable ROUTE-01: fixture tool `ssrf_redirect` issues HTTP 307 toward a loopback trap; encoded Location values must not produce trap hits.
- Adapter documentation in `docs/hooks.md` and draft, non-normative interpretations in PROFILE-GAPS (G-11 through G-18).

### Changed
- Catalogue automation for the 51 existing IDs is now 19 automated, 26 conditional and 6 planned. No IDs were added or removed.

## 0.3.0 — 2026-12-06

### Added
- Loopback-only OAuth test authority with distinct enterprise IdP and MCP authorization-server issuers, RSA signing keys and independent OAuth client registrations.
- RFC 8414 OAuth Authorization Server Metadata endpoints using the required well-known-path insertion before issuer paths, plus JWKS endpoints for both issuers.
- RFC 9728 protected-resource metadata verification that the advertised resource URI and trusted authorization-server issuer match the configured values.
- OAuth Client Credentials token endpoint using `client_secret_basic`, resource indicators and RS256 JWT access tokens (`typ=at+jwt`).
- Complete EMA server-side flow: an ID Token is exchanged at the enterprise IdP using RFC 8693 for an `oauth-id-jag+jwt`, then the ID-JAG is exchanged at the MCP authorization server using the RFC 7523 JWT bearer grant.
- ID-JAG validation for signature/key, `typ`, issuer, authorization-server audience, authenticated-client binding, resource binding, subject, `jti`, `iat` and expiry.
- Test-token minting for expired, wrong-issuer, wrong-audience, insufficient-scope, invalid-signature and unknown-`kid` negative cases; ID Token validation includes multi-audience `azp` checks.
- Authentication tests for RFC 8414 metadata and distinct JWKS, RFC 9728 resource metadata, valid access tokens, token rejection before upstream execution, Client Credentials, and the complete ID Token → ID-JAG → access-token EMA flow.
- A token-fingerprint assertion proving the gateway does not forward the inbound client bearer token unchanged to the upstream MCP server.
- End-to-end reference-gateway integration covering 16 authentication and authorization cases, using distinct IdP and MCP authorization-server client credentials.

### Changed
- Suite version is now `0.3.0`; target EMGP profile remains `0.3.0` and MCP baseline remains `2026-07-28`.
- The test catalogue now includes executable, conditional identity/authentication cases for standard bearer tokens, Client Credentials and EMA.
- Test authority administrative mint endpoints are loopback-only by default; non-loopback binds require an admin token, TLS certificate/key and an HTTPS issuer. Runner configuration rejects non-loopback HTTP gateway/identity URLs unless an explicit isolated-test opt-in is set.

### Explicit limitations
- The authority is a deterministic conformance fixture, not a production IdP or OAuth authorization server. Its ID Token mint endpoint is test-only and does not implement browser sign-in or SAML.
- Client Credentials supports `client_secret_basic`; `private_key_jwt` client authentication is not yet implemented.
- EMA coverage validates both token-exchange legs and principal/resource bindings; it does not implement browser SSO, SAML, external IdP administration APIs, full policy evaluation, production-grade multi-tenant trust management or one-time ID-JAG replay prevention.
- The suite does not yet test token revocation/introspection, signing-key rotation during a run, JWKS cache rollover, DPoP, mTLS, or revocation propagation bounds.
- Events push/webhook delivery, Server Cards, cache isolation, ID-JAG replay prevention and advanced operational fault injection remain planned.
- The suite has not certified a third-party gateway.

## 0.2.0 — 2026-12-06

### Added
- Tasks extension lifecycle test: task creation, immediate retrieval, input-required update, result retrieval and cancellation.
- Conditional cross-principal task-read isolation test.
- Skills listing/get consistency, duplicate-name URI checks, per-file SHA-256 and byte-size verification.
- Skills resource traversal rejection before upstream access.
- MCP Apps UI resource association, MIME type, content and CSP metadata fidelity.
- Events extension poll delivery and conditional cross-principal cursor isolation.
- Explicit test-catalogue uniqueness and runner-handler consistency checks.

### Changed
- The deterministic fixture advertises only implemented extension capabilities. Events is advertised with poll delivery only; push and webhook are not claimed.
- Test catalogue distinguishes automated, conditional and planned cases. Planned tests remain visible as skips, not passes.
- CI runs formatting, race-enabled tests, static analysis and a CGO-disabled build.

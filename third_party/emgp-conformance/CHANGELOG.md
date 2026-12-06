# Changelog

## 0.3.0 — 2026-12-06

### Added
- Loopback-only OAuth test authority with distinct enterprise IdP and MCP authorization-server issuers, RSA signing keys and independent OAuth client registrations.
- RFC 8414 OAuth Authorization Server Metadata endpoints using the required well-known-path insertion before issuer paths, plus JWKS endpoints for both issuers.
- OAuth Client Credentials token endpoint using `client_secret_basic`, resource indicators and RS256 JWT access tokens (`typ=at+jwt`).
- Complete EMA server-side flow: an ID Token is exchanged at the enterprise IdP using RFC 8693 for an `oauth-id-jag+jwt`, then the ID-JAG is exchanged at the MCP authorization server using the RFC 7523 JWT bearer grant.
- ID-JAG validation for signature/key, issuer, authorization-server audience, authenticated-client binding, resource binding, subject and expiry.
- Test-token minting for expired, wrong-issuer, wrong-audience, insufficient-scope, invalid-signature and unknown-`kid` negative cases; ID Token validation includes multi-audience `azp` checks.
- Authentication tests for RFC 8414 metadata and distinct JWKS, valid access tokens, token rejection before upstream execution, Client Credentials, and the complete ID Token → ID-JAG → access-token EMA flow.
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

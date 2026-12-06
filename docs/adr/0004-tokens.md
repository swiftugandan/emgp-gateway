# ADR-0004: Tokens

- Status: draft
- Date: 2026-12-06

## Context

The gateway is an OAuth resource server. Forwarding the inbound bearer to the upstream would fail AUTHN-01 (the fixture compares SHA-256 digests) and would leak client credentials.

## Decision

Validate JWT access tokens against trusted authorization-server JWKS. Never forward the inbound `Authorization` header. Apply a configured `CredentialSource` (`none`, `static`, or `oauth_client_credentials`) after stripping inbound credentials.

## Consequences

Workstream B implements compact JWS verification. F0 ships `none` so CORE tests can pass against the fixture. CI later uses a runtime-generated static token.

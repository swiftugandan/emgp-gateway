# ADR-0004: Tokens

- Status: accepted
- Date: 2026-12-06

## Context

The gateway is an OAuth resource server. Forwarding the inbound bearer to the upstream would fail AUTHN-01 (the fixture compares SHA-256 digests) and would leak client credentials.

## Decision

Validate JWT access tokens against trusted authorization-server JWKS. Never forward the inbound `Authorization` header. Apply a configured `CredentialSource` (`none`, `static`, or `oauth_client_credentials`) after stripping inbound credentials.

## Consequences

Compact JWS verification lives in `internal/identity/jwt`. CI uses a runtime-generated static upstream token so AUTHN-01 can prove the inbound bearer is not forwarded.

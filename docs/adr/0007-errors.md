# ADR-0007: Errors

- Status: accepted
- Date: 2026-12-06

## Context

Agents and humans both need to act on a rejection. HTTP status alone is not enough, and JSON-RPC `message` is not stable.

## Decision

Every rejection is a `gwerr.Error` with `reason`, `hint`, `docs` URL and `retryable`. `mcp.WriteError` writes those fields into `error.data`. Reasons are snake_case and documented in `docs/errors.md`.

## Consequences

Constructors live in `internal/gwerr/reasons_<area>.go`. Do not invent ad-hoc JSON-RPC envelopes.

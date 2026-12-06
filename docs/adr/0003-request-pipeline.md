# ADR-0003: Request pipeline

- Status: draft
- Date: 2026-12-06

## Context

Authentication, header checks, authorization and extension guards must run in a fixed order. HTTP middleware hides that order and has no predicate for "buffer this response".

## Decision

One linear pipeline with numeric phases. Stages return an error to reject. Only the Forwarder talks to the upstream MCP server. Response hooks run after a successful forward. `Applies` decides buffering versus streaming.

Authenticate before parse so an anonymous caller learns nothing about the protocol.

## Consequences

Check-order collisions are explicit. A missing protocol header is `-32020` (missing), not `-32022` (unsupported). Workstreams add stages through constructors already called from `wire.go`.

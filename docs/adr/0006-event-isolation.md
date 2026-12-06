# ADR-0006: Event isolation

- Status: draft
- Date: 2026-12-06

## Context

Fixture cursors are guessable (`cursor:v1:0`). Bob replaying Alice's cursor must be denied. EVENT-01 only checks that cursors are non-empty and advance, so sealing is compatible.

## Decision

HMAC-seal cursors with a key ring from `EMGP_CURSOR_KEYS`. Payload binds route, principal, event name, upstream cursor and expiry. Sealing is stateless across replicas. A null cursor is forwarded as is.

## Consequences

Workstream C implements `ec1.<kid>.<payload>.<mac>`. F0 forwards events unchanged so EVENT-01 passes.

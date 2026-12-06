# ADR-0011: Discovery truthfulness

- Status: accepted
- Date: 2026-12-06

## Context

`server/discover` must not advertise extensions the gateway does not mediate. Lying about Tasks, Skills, UI or Events would pass CORE-02 against the fixture and fail clients in production.

## Decision

F0 passes `server/discover` through so CORE-02 can run. Workstream A adds a discover filter that keeps only extensions the gateway mediates (Tasks, Skills, UI, Events with poll) and strips the rest.

## Consequences

The filter is `protocol.NewDiscoverFilter`. It is a response hook. It buffers `server/discover` only. Other methods still stream.

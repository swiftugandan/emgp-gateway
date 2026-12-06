# ADR-0010: Telemetry

- Status: draft
- Date: 2026-12-06

## Context

Operators need logs, metrics and traces. Bundling OpenTelemetry in the core binary would violate ADR-0001.

## Decision

`log/slog` JSON logs. Metrics and Tracer interfaces in `internal/telemetry`, with a no-op implementation in F0. W3C `traceparent` propagation. Prometheus text registry and OTel export land in workstream D / `contrib/otel`.

Never log tokens, `Authorization` headers, bodies, arguments or cursors.

## Consequences

A log-capture test greps for a minted token and must not find it.

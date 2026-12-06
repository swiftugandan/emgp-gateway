# ADR-0009: Admin surface

- Status: accepted
- Date: 2026-12-06

## Context

The suite's authority refuses non-loopback binds without TLS and an admin token. The gateway should follow the same rule.

## Decision

A separate admin listener, loopback by default. Non-loopback requires an admin token and TLS. M1 is JSON only and read-only. The admin web page is workstream E after M1.

## Consequences

`/healthz` and `/readyz` are also on the public listener. `/admin/v1/*` is not. JSON handlers are `GET /admin/v1/status`, `GET /admin/v1/audit` and `GET /admin/v1/conformance`. Metrics are `GET /metrics` on the admin listener when `telemetry.metrics` is true.

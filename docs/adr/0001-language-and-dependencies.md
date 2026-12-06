# ADR-0001: Language and dependencies

- Status: draft
- Date: 2026-12-06

## Context

The gateway must stay auditable and small. Third-party HTTP stacks and telemetry SDKs pull large SBOMs and make depguard meaningless.

## Decision

Implement the gateway in Go 1.22 (the suite's floor). Core packages import only the standard library and this module. golangci-lint `depguard` enforces that. Optional integrations such as OpenTelemetry export live in separate modules under `contrib/`.

## Consequences

Workstreams cannot add a module to the root `go.mod`. An OpenTelemetry exporter is a `contrib/otel` module, not an import from `internal/`.

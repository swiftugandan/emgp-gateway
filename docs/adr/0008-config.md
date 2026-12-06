# ADR-0008: Config

- Status: accepted
- Date: 2026-12-06

## Context

YAML anchors, unknown fields and inline secrets make production configs undebuggable and unsafe.

## Decision

Strict JSON only (`DisallowUnknownFields`). Secrets only by `*_env` / `*_file`. `Validate()` returns every `FieldError` at once, with path and hint. The live snapshot is an `atomic.Pointer`; reload means load, validate, then swap, keeping the last known good.

## Consequences

Every struct field is defined in `internal/config`. Validation for a workstream lives in `validate_<area>.go` only. Changing a field is a `contract-change` pull request.

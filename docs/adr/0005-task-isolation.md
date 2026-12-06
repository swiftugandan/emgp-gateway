# ADR-0005: Task isolation

- Status: accepted
- Date: 2026-12-06

## Context

TASK-01 checks that the fixture's last `Mcp-Name` equals the task ID the client saw. Opaque wrapping of task IDs fails that test.

## Decision

Keep upstream task IDs byte-for-byte. Isolation is an ownership store keyed by `(routeID, taskId) → Principal.Key()`. A different principal, or an unknown task, gets the same 403 `task_not_owned` so there is no existence oracle. Nothing goes upstream on a deny.

## Consequences

The memory store is the M1 default. Multi-replica isolation needs a shared store behind the same `Store` interface (risk R6).

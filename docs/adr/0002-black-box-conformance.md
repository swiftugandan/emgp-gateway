# ADR-0002: Black-box conformance is the acceptance gate

- Status: accepted
- Date: 2026-12-06

## Context

EMGP defines behaviour through a suite, not through a certification mark. The suite is MIT-licensed and was supplied as a zip.

## Decision

Vendor the suite at `third_party/emgp-conformance/` unmodified, as its own Go module. Pin it with a tree digest in `UPSTREAM.md`. CI recomputes the digest. `make conformance` runs the suite against the gateway over the network. The gateway must not import the suite's packages.

## Consequences

Accidental edits to the vendored tree fail CI. Suite upgrades are their own pull request. Claims stay honest: the suite is not a certification authority.

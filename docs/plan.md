# Plan

Milestone *Foundation* (F0) builds the scaffolding every later workstream codes against. Milestone *M1 conformance* turns the remaining 24 runnable suite tests green. *Pro-grade polish* is post-M1.

The Go interface contract is [contract.md](contract.md). Architecture is [architecture.md](architecture.md). Decisions are [adr/](adr/).

## F0 acceptance

`make conformance` shows 13 PASS (ledger `conformance/expect.d/f0.txt`), 24 pending, 14 planned SKIP. Five of the 13 (AUTHN-00, AUTHZ-CC-02, AUTHZ-EMA-02/04/05) test the suite's authority and check the harness, not the gateway.

Honest claim after M1: passes the 37 runnable tests of EMGP conformance suite v0.3.0; 14 planned tests are not yet automated by the suite; not a certification.

## Workstreams after F0

| Stream | Owns | Tests |
|---|---|---|
| A | protocol headers, discover filter, replica harness | CORE-01, 03, 05, 13–18 |
| B | JWT, JWKS, RFC 9728, scopes, upstream credentials | AUTHN-01–08, AUTHZ-01, AUTHZ-CC-01, AUTHZ-EMA-01, AUTHZ-EMA-03 |
| C | tasks ownership, cursor sealing, skill URI guard | TASK-02, EVENT-02, SKILL-02 (keep TASK-01, SKILL-01, APP-01, EVENT-01 green) |
| D | admin JSON API, audit ring, Prometheus, compose, goreleaser publish | ops surface |

Do not start the admin web page (`internal/admin/ui/`). That is workstream E after M1.

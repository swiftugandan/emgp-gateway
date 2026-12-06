# EMGP Conformance Suite — implementation roadmap

The suite grows in vertical slices. Each increment must add executable assertions, deterministic fixtures and evidence output; catalogue-only tests are not counted as implementation progress.

## v0.1.0 — Protocol foundation (delivered)

- Black-box runner and JSON/JUnit reporting.
- Mock upstream with a control-plane counter.
- Protocol version and required-header rejection paths.
- Discovery metadata and cache-hint checks.
- JSON-RPC response fidelity and MRTR forwarding.
- Conditional replica, request-size and anonymous direct-call checks.

## v0.2.0 — Extension fidelity and initial enterprise isolation (delivered)

- Tasks creation, polling, update, cancellation and task-ID routing metadata.
- Cross-principal task-read denial with two distinct credentials.
- Skills list/get and per-file SHA-256/size verification.
- Duplicate skill-name preservation using origin-qualified URIs.
- Skill path traversal rejection before upstream resource access.
- MCP Apps tool/resource association and UI content/CSP metadata preservation.
- Events poll capability, catalogue, cursor bootstrap, pagination and payload fidelity.
- Conditional cross-principal event cursor isolation.
- Required `Mcp-Name` handling for `resources/read` and Tasks routing headers.

**Exit criteria:** the reference shim passes all new automated extension checks, and denied requests are proven not to reach the upstream fixture. This does not claim end-to-end conformance for app hosts, Events push or Events webhooks.

## v0.3.0 — Identity and token-exchange foundation (delivered)

- Local non-production OAuth authority with separate enterprise IdP and MCP authorization-server issuers, signing keys and client registrations.
- RFC 8414 Authorization Server Metadata and JWKS discovery for both issuers.
- RFC 9728 protected-resource metadata verification.
- OAuth Client Credentials using `client_secret_basic` and the `resource` parameter.
- Full server-side EMA token flow: ID Token → RFC 8693 ID-JAG → RFC 7523 JWT-bearer exchange → resource-bound access token.
- Negative checks for access-token issuer, audience, expiry, signature, `kid` and scope.
- ID-JAG checks for signature, `typ`, issuer, AS audience, client ID, resource, subject, `jti`, `iat` and expiry.
- Negative identity assertions (wrong issuer/client audience, expiry and multi-audience `azp` binding), malformed ID-JAG claims and raw ID-JAG rejection at the resource endpoint.
- Guarded test-authority administration: loopback-only by default; non-loopback requires TLS, an admin token and HTTPS issuer.
- End-to-end reference-gateway integration with 16 identity/authentication assertions and proof of no upstream execution on denied calls.

**Exit criteria:** all 16 selected auth integration cases pass against the reference shim, distinct IdP and resource-server clients are exercised, and rejected access credentials cause no upstream side effect. This does not certify an independent gateway.

**Known v0.3.0 identity gaps:** ID-JAG replay detection, `private_key_jwt`, browser SSO, SAML, multi-tenant IdP trust policy, key rollover, token introspection/revocation and production authorization policy integration.

## v0.3.1 — Identity hardening (next recommended slice)

- ID-JAG replay test and a bounded one-time assertion store in the local authority, with explicit distributed-deployment requirements.
- `private_key_jwt` client authentication for the authorization-server and IdP clients.
- JWKS rotation and cache rollover tests, including unknown-key recovery and stale-key rejection.
- Optional introspection/revocation fixture and declared revocation-latency assertions.

**Exit criteria:** replay, multi-audience validation and key-rollover cases are automated and produce auditable evidence. Production SSO/SAML integration remains an external adapter concern.

## v0.4.0 — Per-operation authorization and policy context

- Build method-level authorization matrix for tools, prompts, resources, Tasks, Skills, MCP Apps actions and Events operations.
- Test tool listing versus invocation, including hidden tools and direct unlisted invocation.
- Verify principal, tenant, actor/delegation and client context survive routing without being confused with upstream credentials.
- Test authorization at every operation boundary, including task get/update/cancel and event poll/subscribe/listen.
- Policy decision failure, stale policy snapshots, deny-overrides and audit correlation.
- Cross-tenant isolation fixtures and request-context binding.

**Exit criteria:** each advertised module has operation-specific allow/deny tests for at least two principals and two tenants; every denial is shown not to reach the upstream fixture.

## v0.5.0 — Events delivery and streaming transport

- Events push streams: SSE framing, subscription correlation, heartbeat, cancellation, reconnect and cursor replay.
- Events webhooks: registration, TTL refresh, signature verification, HTTPS callback validation, SSRF protections and delivery retry behavior.
- `subscriptions/listen`: acknowledgement, filter preservation, change notifications, stream closure, cancellation and reconnect.
- Backpressure, slow consumers, truncated/replayed events and bounded delivery queues.

**Exit criteria:** each advertised Events delivery mode is tested independently with deterministic stream and webhook fixtures.

## v0.6.0 — Cache and federation

- Cache tests for `public` and `private` scopes, per-principal keys, TTL bounds, invalidation and stale policy snapshots.
- Federation collision and provenance tests across two or more upstreams.
- Durable task mapping and routing across gateway replicas and upstream restart.
- Server Cards schema revision, endpoint provenance, TLS/redirect validation, stale metadata and approval gates.

**Exit criteria:** transport, caching and federation assertions execute automatically against repeatable multi-upstream fixtures.

## v0.7.0 — Enterprise operations and adversarial testing

- DNS rebinding, redirect, SSRF, parser-differential and request-smuggling test environments.
- Retry safety after an uncertain side effect.
- Atomic config rollout, rollback and last-known-good behaviour.
- Tenant quota isolation, circuit isolation, audit delivery failure, retention and tamper-evidence integration.
- Load, soak and fault-injection profiles with reproducible workload definitions and explicit SLOs.

**Exit criteria:** failure-path and security scenarios are repeatable in CI or a controlled integration environment; performance assertions use declared SLOs and topology, not universal hard-coded thresholds.

## Conformance release gate

A suite release may be called an EMGP conformance suite only when:

1. Every mandatory EMGP-Core requirement maps to an automated test or a precisely documented manual test.
2. Every test has a unique ID, requirement mapping, fixture prerequisites, deterministic expected outcome and evidence record.
3. Every claimed optional module has its required test set executed; not-claimed modules are reported as such, never as passing.
4. Negative tests verify both the client-facing rejection and the absence of forbidden upstream side effects.
5. The report pins the gateway build, EMGP version, MCP revision, extension revisions, suite version and configuration digest.
6. The full suite is run against at least one independent gateway implementation before a release is labelled interoperable.

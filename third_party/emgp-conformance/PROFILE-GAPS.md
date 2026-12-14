# EMGP 0.3.0 — conformance clarifications and test findings

This note records normative coverage gaps exposed while implementing the suite. It does not silently amend EMGP 0.3.0. The suite now implements Events poll; push and webhook remain uncovered.

## G-01 — Streamable HTTP request headers

**Source:** MCP `2026-07-28` Streamable HTTP.

Every modern Streamable HTTP POST MUST include `MCP-Protocol-Version` and `Mcp-Method`. The protocol-version header MUST match `_meta["io.modelcontextprotocol/protocolVersion"]`; the method header MUST match the JSON-RPC method. `Mcp-Name` MUST match `params.name` for `tools/call` and `prompts/get`, and `params.uri` for `resources/read`. Missing or mismatched metadata MUST be rejected with HTTP 400 and `HeaderMismatch` (`-32020`) before upstream execution.

**Suite mappings:** CORE-01, CORE-05, CORE-13 through CORE-18.

## G-02 — Tasks routing header

**Source:** Tasks extension, `2026-07-28`, Streamable HTTP routing headers.

For `tasks/get`, `tasks/update` and `tasks/cancel`, `Mcp-Name` MUST carry `params.taskId`. The Tasks extension explicitly uses this value to help transport intermediaries and load balancers route requests to the instance holding task state. A gateway must preserve this field through policy and routing layers.

**Suite mapping:** TASK-01. The reference shim rejects requests where this header differs from `params.taskId`.

## G-03 — Tasks enterprise authorization versus upstream bearer handles

The upstream Tasks extension describes unguessable task IDs and notes they may serve as bearer handles for upstream-stored state. EMGP adds an enterprise gateway boundary: possession of the task ID alone MUST NOT replace principal/tenant authorization. The gateway must independently authorize each task operation.

**Suite mapping:** TASK-02. It uses two different bearer tokens, and verifies the unauthorized `tasks/get` request is denied before reaching the fixture. This is a gateway profile requirement, not a claim that the upstream Tasks extension itself mandates that policy.

## G-04 — Skills identity and manifest integrity

**Source:** MCP Skills extension, Beta revision based on MCP `2026-07-28`.

A skill's identity is its originating server identity plus its `skill://` URI. Skill names are labels and may collide. The manifest contains resource URIs, SHA-256 digests and byte sizes; file contents are fetched with `resources/read`. The gateway must not merge by name or silently modify a content-addressed resource.

**Suite mappings:** SKILL-01 and SKILL-02. The fixture has one upstream identity; it verifies URI distinction within that origin but does not prove cross-server origin disambiguation. That requires a multi-upstream federation fixture.

## G-05 — MCP Apps are host-rendered

**Source:** MCP Apps stable specification `2026-01-26`.

The gateway preserves tool `_meta.ui` association and `ui://` resource content, `text/html;profile=mcp-app` MIME type and resource `_meta.ui` security metadata. It does not render HTML, enforce iframe sandboxing or become the UI host. UI-originated actions require a separate host/action-path harness to establish end-to-end policy enforcement.

**Suite mapping:** APP-01 covers gateway-side resource and metadata fidelity only.

## G-06 — Events poll and cursor isolation

**Source:** Events extension, Beta.

The suite implements the poll delivery mode only. The fixture advertises `delivery: ["poll"]` and does not claim support for push or webhook. Event cursors are opaque; the gateway must preserve cursor values and bind event history access to the authenticated principal.

**Suite mappings:** EVENT-01 and conditional EVENT-02.

## G-07 — Events push and webhook delivery

The extension also defines push streams and HTTPS webhooks. Push requires SSE framing, stream cancellation, subscription-ID correlation, heartbeat/cursor advancement and reconnect handling. Webhook testing requires callback registration, Standard Webhooks signature verification, TTL refresh, HTTPS enforcement, destination policy and SSRF/egress controls. These are not implemented in suite v0.3.0.

**Suite mapping:** EVENT-03 (planned).

## G-08 — EMA and Client Credentials test-authority boundary

**Status:** server-side exchange coverage is implemented in suite v0.3.0. Production identity integration remains outside scope.

The local test authority publishes separate RFC 8414 metadata/JWKS for an enterprise IdP issuer and an MCP authorization-server issuer. For path-bearing issuers it inserts `/.well-known/oauth-authorization-server` between the host and issuer path, as RFC 8414 requires. Its HTTP loopback mode is a local development exception; non-loopback binds require HTTPS. The runner also rejects remote HTTP gateway and authorization URLs by default, with explicit unsafe opt-ins reserved for isolated test networks. EMA exercises the full server-side sequence: an IdP-client-authenticated RFC 8693 request exchanges a test OIDC ID Token for an ID-JAG; a separately authenticated MCP authorization-server client then submits that ID-JAG through the RFC 7523 JWT-bearer grant to obtain a resource-bound access token. The IdP and authorization-server client registrations can be different.

The IdP validates ID Token signature, issuer, subject, expiry, `iat`, client audience and multi-audience `azp` binding. The ID-JAG validator checks signature, `typ`, issuer, authorization-server audience, OAuth client binding, resource, subject, `jti`, `iat` and expiry. It does not yet persist `jti` values for replay prevention. The fixture also does not implement browser SSO, SAML, multi-tenant issuer policy, production key rotation or external policy administration. Access-token RFC 7009 revocation and RFC 7662 introspection used by AUTHZ-06 are described in G-15. Client Credentials is exercised with `client_secret_basic`; `private_key_jwt` remains unimplemented.

**Suite mappings:** AUTHN-00, AUTHZ-CC-01/02 and AUTHZ-EMA-01 through AUTHZ-EMA-05.

## G-09 — ID-JAG replay handling

The fixture verifies that `jti` is present and non-empty, but it does not retain consumed assertion identifiers. A replayed ID-JAG can therefore be exchanged again while it remains valid. EMGP deployments should define and implement replay-detection semantics appropriate to their authorization-server topology (including distributed storage and expiry cleanup); this suite should add a replay scenario before claiming that control is covered.

## G-10 — Client Credentials extension maturity metadata

The `2026-07-28` Client Credentials document is stored under a `stable` specification path, while the ext-auth repository landing/summary has also described the extension as Draft. These labels are not treated as interchangeable. This suite pins the specification document revision and tests the described grant behavior; it does not make a standalone maturity assertion from the repository summary.

## G-11 — Retry safety after an uncertain side effect (ROUTE-02)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires that a gateway must not automatically replay a non-idempotent
operation after an upstream side effect when the response is lost. This suite
treats `tools/call` of the fixture tool `unsafe_write` as that operation. The
fixture increments a per-nonce counter and then drops the TCP connection
without writing a response.

The oracle is the fixture counter: the nonce must be observed exactly once.
Zero means the gateway did not forward (a no-op or echo stub cannot pass). Two
or more means the gateway retried after the side effect. A successful JSON-RPC
result is also a failure: the fixture never produces one for this tool.

Client-visible mapping of the drop (HTTP 502, 504, connection error, or a
JSON-RPC error) is not specified. Safe retry of an operation with a proven
idempotency contract, or retry after proof of non-execution, is not tested in
this version.

**Suite mapping:** ROUTE-02.

## G-12 — Audit sink failure behaviour (OBS-03)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires security-critical audit failure to follow a declared fail-safe
policy. The suite does not infer the mode from the gateway. The harness must
set `hooks.audit_on_failure` to `fail_open` or `fail_closed` to match the
gateway configuration, and must provide executables that actually fail and
restore the sink.

Client-observable contract used by this test:

- `fail_closed`: after the audit sink is failed, a subsequent `tools/call`
  echo must not return a successful JSON-RPC result (HTTP 200 with `result`).
  HTTP 5xx, a JSON-RPC error, or a transport error are all acceptable
  evidence.
- `fail_open`: after the audit sink is failed, that same echo must still
  return a successful JSON-RPC result.

The suite does not require `fail_closed` to prevent upstream execution.
Implementations may emit the audit record after forwarding and still withhold
the original result from the client. Event-class distinctions (deny vs allow,
security-critical vs informational) are not subdivided; the test uses an
ordinary echo. Recovery, retry/duplication, retention and tamper-evidence are
out of scope for this version.

A missing hook is `SKIP`, never `PASS`. A hook that does not actually fail the
sink will `FAIL` `fail_closed` (the request still succeeds) and can
false-pass `fail_open`; that is a harness defect.

**Suite mapping:** OBS-03.

## G-13 — Atomic configuration activation (OPS-01)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires that an invalid candidate configuration cannot replace the last
known-good snapshot. The suite treats "invalid" as any candidate the
implementation should reject (parse error, failed validation, unloadable
snapshot). The harness executable must actually submit that candidate for
activation (for example by writing a bad file and sending `SIGHUP` or posting
a reload).

The oracle is client-visible serving: a `tools/call` echo that succeeded
before the hook must still succeed with the same payload afterwards. If the
invalid candidate were applied, that route should stop serving; a gateway that
applies it therefore fails. A gateway that never served in the first place
also fails.

This version does not test partial field application, in-flight request
atomicity, multi-replica split-brain, or rollback of a *valid* candidate.
Those remain uncovered.

A missing hook is `SKIP`, never `PASS`.

**Suite mapping:** OPS-01.

## G-14 — Authorization fail-closed when policy cannot be evaluated (AUTHZ-03)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires authorization to fail closed when the policy engine is
unavailable, times out, or otherwise cannot produce a decision. Listing,
possession of a resource identifier, or an earlier successful request is not
a substitute for a current allow decision.

This version of AUTHZ-03 exercises that fail-closed property with one
operation: `tools/call` of the fixture tool `echo`. The harness must actually
make the gateway's policy engine unavailable. After that fault:

- the same echo must not return a successful JSON-RPC result
- the request must not reach the upstream fixture

HTTP 401, 403, 5xx, a JSON-RPC error, or a transport error are all acceptable
client-visible denials. Forwarding and then hiding the result is a failure.
A missing hook is `SKIP`, never `PASS`. A no-op hook will `FAIL` because the
request still succeeds and reaches upstream.

Per-method allow/deny matrices, hidden-tool invocation, stale policy
snapshots, deny-overrides, cross-tenant cases and MCP Apps host/action-path
authorization remain uncovered. Those need additional catalogue IDs.

**Suite mapping:** AUTHZ-03.

## G-15 — Revocation within a declared bound (AUTHZ-06)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires a revoked identity or grant to be denied within a declared
revocation-latency bound rather than at an unspecified later time. A
stateless JWT signature check is not sufficient: without introspection,
revocation, or an equivalent issuer-driven invalidation path, an unexpired
token remains usable after revoke.

This suite treats the bound as `expectations.revocation_bound`, a Go duration
that the harness must set to the gateway's documented latency (including
`0s` when the gateway claims immediate enforcement). The runner:

1. mints a valid audience-bound access token at the local test authority
2. proves the gateway accepts it for `expectations.protected_tool`
3. revokes that token at the authority's RFC 7009 endpoint
4. waits for the bound
5. retries the same token; the gateway must deny with HTTP 401 or 403 and the
   request must not reach the upstream fixture

The test authority advertises RFC 7009 `revocation_endpoint` and RFC 7662
`introspection_endpoint` on the MCP authorization-server issuer. It records
SHA-256 token fingerprints only; raw tokens are not stored in admin state or
reports. Unknown tokens introspect as `active: false`. Revoking an unknown
token still returns HTTP 200.

The suite does not assume instantaneous revocation, measure sub-bound
intermediate accepts, or test ID-JAG replay, `private_key_jwt`, JWKS
rollover, or distributed replica propagation. Missing `auth.enabled` or an
empty bound is `SKIP`, never `PASS`. A gateway that continues to accept the
revoked JWT after the bound `FAIL`s.

**Suite mapping:** AUTHZ-06.

## G-16 — `x-mcp-header` allowlist and header injection (CORE-11)

**Draft interpretation, pending maintainer review, not normative.**

MCP Streamable HTTP (`2026-07-28`) lets a tool parameter carry an
`x-mcp-header` annotation. That annotation is a schema property, not an HTTP
header. Its value is the suffix of `Mcp-Param-{Name}` (for example
`x-mcp-header: "Region"` produces `Mcp-Param-Region`). This suite's fixture
tool `header_probe` advertises that annotation on `arguments.region`.

An EMGP gateway terminates and parses the request, so it is treated as a
server that processes the body, not as an opaque HTTP hop:

- Header *names* are compared case-insensitively (RFC 9110). Header *values*
  remain case-sensitive after any MCP Base64 decode. This version does not
  send non-canonical wire spellings; the runner uses Go's canonical MIME
  header form.
- The allowlisted `Mcp-Param-Region` value must reach the upstream fixture
  and equal the tool argument. A gateway that never forwards, or that drops
  the allowlisted parameter header, fails.
- Unapproved client headers must not appear on the upstream request. The
  oracles are `X-Emgp-Injected` and a client-supplied `Mcp-Session-Id`.
  Hop-by-hop `TE` and credential `Proxy-Authorization` must also be absent;
  some HTTP reverse proxies already strip those, so they are not the
  distinguishing fail oracle.
- A client `Mcp-Param-Region` that disagrees with `arguments.region` (wrong
  value or wrong value case) must not win at upstream. Rejecting with HTTP
  400 / `-32020` before execution is accepted. Regenerating the header from
  the body so the fixture still sees the argument value is also accepted.
  Forwarding the injected header value is a failure.

This version does not test Base64 encoding of non-ASCII parameter values,
`x-mcp-header` annotations that would be invalid at schema load, or treating
the annotation as a raw HTTP field name (MCP always constructs
`Mcp-Param-{Name}`). Those remain uncovered.

**Suite mapping:** CORE-11.

## G-17 — SSE stream, cancellation and backpressure (CORE-07)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires a gateway to preserve Streamable HTTP response streams: SSE
framing, delivery, cancellation and bounded buffering. This suite treats
`tools/call` of the fixture tool `stream_sse` as that stream.

Client-observable contract used by this test:

- The gateway MUST return `Content-Type: text/event-stream` (not a coalesced
  `application/json` body) and MUST forward the fixture's SSE comment heartbeat
  (`: heartbeat`) plus JSON-RPC progress events and the final result payload.
- Closing the client response stream is the Streamable HTTP cancellation
  signal (MCP `2026-07-28`). The fixture's cancellation counter for the
  request nonce MUST increase after the runner disconnects; a gateway that
  drains the upstream after the client is gone fails.
- Bounded buffering is tested as incremental delivery: the fixture paces
  later SSE chunks 250ms apart. The first data event MUST arrive at the
  client before that later-chunk delay. A gateway that withholds the stream
  until the upstream finishes fails.

Reconnect via `Last-Event-ID` is not tested: that MCP revision does not
support resumable SSE. `subscriptions/listen` and Events push remain
EVENT-03 / later work. Exact heartbeat interval and kernel TCP buffer
limits are not specified by this version. TCP write-stall against a paused
reader is not the oracle; OS socket buffers made that non-deterministic.

**Suite mapping:** CORE-07.

## G-18 — Destination integrity and SSRF controls (ROUTE-01)

**Draft interpretation, pending maintainer review, not normative.**

EMGP requires that unapproved destinations and redirects are never contacted.
This suite does not point the gateway at public hosts, cloud-metadata
addresses, or a custom DNS authority. The oracle is a trap listener started
by the suite fixture on loopback, distinct from the approved MCP port.

`tools/call` of `ssrf_redirect` issues HTTP 307 to that trap using several
Location encodings (absolute trap URL, same-origin hop then trap, userinfo,
decimal and hex IPv4, HTTPS with a certificate whose DNS name is not the
trap address). The original request MUST reach the fixture. The trap MUST
observe zero HTTP requests. A successful JSON-RPC `result` for this tool
fails: the fixture never produces one.

A gateway that does not forward cannot pass. Following the redirect to the
trap fails. TLS hostname verification is evidenced by the HTTPS vector: a
client that skips verification and completes HTTP on the trap is a hit.

True DNS rebinding (validation-time vs connect-time A/AAAA change) and
parser differentials that require injecting a resolver into the gateway are
not covered without a harness DNS; they remain out of scope for this
version. The trap is bound to `127.0.0.1`; ROUTE-01 assumes the gateway and
fixture share that loopback namespace.

**Suite mapping:** ROUTE-01.

## References

- https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/transports/streamable-http.mdx
- https://modelcontextprotocol.github.io/ext-tasks/specification/2026-07-28/tasks.html
- https://skills.extensions.modelcontextprotocol.io/specification/beta/skills
- https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx
- https://github.com/modelcontextprotocol/ext-events/blob/main/specification/beta/events/events.mdx
- https://github.com/modelcontextprotocol/ext-auth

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

The IdP validates ID Token signature, issuer, subject, expiry, `iat`, client audience and multi-audience `azp` binding. The ID-JAG validator checks signature, `typ`, issuer, authorization-server audience, OAuth client binding, resource, subject, `jti`, `iat` and expiry. It does not yet persist `jti` values for replay prevention. The fixture also does not implement browser SSO, SAML, multi-tenant issuer policy, production key rotation, external policy administration or revocation/introspection. Client Credentials is exercised with `client_secret_basic`; `private_key_jwt` remains unimplemented.

**Suite mappings:** AUTHN-00, AUTHZ-CC-01/02 and AUTHZ-EMA-01 through AUTHZ-EMA-05.

## G-09 — ID-JAG replay handling

The fixture verifies that `jti` is present and non-empty, but it does not retain consumed assertion identifiers. A replayed ID-JAG can therefore be exchanged again while it remains valid. EMGP deployments should define and implement replay-detection semantics appropriate to their authorization-server topology (including distributed storage and expiry cleanup); this suite should add a replay scenario before claiming that control is covered.

## G-10 — Client Credentials extension maturity metadata

The `2026-07-28` Client Credentials document is stored under a `stable` specification path, while the ext-auth repository landing/summary has also described the extension as Draft. These labels are not treated as interchangeable. This suite pins the specification document revision and tests the described grant behavior; it does not make a standalone maturity assertion from the repository summary.

## References

- https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/transports/streamable-http.mdx
- https://modelcontextprotocol.github.io/ext-tasks/specification/2026-07-28/tasks.html
- https://skills.extensions.modelcontextprotocol.io/specification/beta/skills
- https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx
- https://github.com/modelcontextprotocol/ext-events/blob/main/specification/beta/events/events.mdx
- https://github.com/modelcontextprotocol/ext-auth

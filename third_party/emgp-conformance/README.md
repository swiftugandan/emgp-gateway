# EMGP Conformance Suite

**Suite version:** 0.3.0  
**Target profile:** EMGP 0.3.0  
**MCP baseline:** `2026-07-28`  
**Implementation:** Go 1.22+, standard library only

This is a black-box conformance test runner. It sends real MCP requests to a configured gateway endpoint and evaluates externally observable behaviour. It does not assume a vendor-specific administration API.

> This is not a certification authority or a complete EMGP conformance suite. Tests marked `automated` have runnable assertions; `conditional` tests are also implemented but require explicit configuration or topology; `planned` tests are not implemented and are reported as `SKIP`, never `PASS`.

## v0.3.0 additions

This release adds a local test authorization environment and runnable identity tests:

- **Authorization-server metadata/JWKS:** separate enterprise IdP and MCP authorization-server issuers, RFC 8414 metadata and RSA JWKS with distinct signing keys.
- **Resource metadata:** verify RFC 9728 metadata points at the exact canonical MCP resource and lists the trusted authorization-server issuer.
- **Bearer validation:** valid, expired, wrong-issuer, wrong-audience, insufficient-scope, invalid-signature and unknown-`kid` cases. Denied requests must not reach the upstream fixture.
- **Token handling:** hash-only upstream evidence verifies the inbound client bearer token is not forwarded unchanged. The fixture never stores or returns the raw credential.
- **OAuth Client Credentials:** a `client_secret_basic` grant with a required `resource` indicator and explicit machine-principal claims.
- **EMA:** a distinct enterprise IdP client submits a test ID Token to an RFC 8693 token-exchange endpoint and receives an `oauth-id-jag+jwt`. A separate MCP authorization-server client submits the ID-JAG through the RFC 7523 JWT-bearer grant. The test authority validates ID Token issuer, client audience, expiry and multi-audience `azp`, then validates ID-JAG issuer, audience, client binding, resource, expiry, `jti` and `iat`; the gateway sees only the resulting resource access token.
- **Client separation:** the IdP client and MCP authorization-server client have independent IDs and secrets. The default is to reuse the same credentials for a simple local setup, but the test integration uses deliberately different clients.
- **Admin surface:** local token-minting endpoints are loopback-only when no admin token is configured. Non-loopback binds require an admin token, TLS certificate/key and an HTTPS issuer.

The test authority is deterministic and non-production. It mints test ID Tokens through a local admin hook; it does not implement browser login, a full OIDC Authorization Code flow, SAML, enterprise policy administration, or production key management. It does implement the two server-side legs: the enterprise IdP exchanges the ID Token for an ID-JAG, and the MCP authorization server exchanges the ID-JAG for a resource access token. The ID-JAG is an assertion for the MCP authorization server, not a bearer token for the gateway.

## v0.2.0 additions

This release adds deterministic, executable tests for:

- **Tasks:** task creation, immediate `tasks/get`, `input_required` / `inputRequests`, `tasks/update` / `inputResponses`, completed result retrieval, cancellation acknowledgement, and task-ID routing in `Mcp-Name` for task methods.
- **Task isolation:** conditional cross-principal access denial. A second authenticated test principal must be unable to read a task created by the primary principal, and the denied request must not reach the upstream.
- **Skills:** duplicate names with distinct URIs, `skills/list` / `skills/get` consistency, resource manifest integrity, SHA-256 digest and byte-size verification for every file.
- **Skills path safety:** traversal URI rejection before upstream resource access.
- **MCP Apps:** tool-to-UI-resource association, `ui://` identity, `text/html;profile=mcp-app` content, HTML byte preservation and UI CSP metadata preservation. The runner does not render the UI.
- **Events poll:** capability negotiation, event catalogue and schemas, null-cursor bootstrap, bounded polling, opaque cursor advancement, event payload fidelity and unknown-event handling.
- **Events cursor isolation:** conditional cross-principal replay denial using two distinct credentials; a denied poll must not reach the upstream.
- **Transport metadata:** `Mcp-Name`/`params.uri` mismatch rejection for `resources/read`.

The test fixture deliberately includes two Skills with the same `frontmatter.name` but different `skill://` URIs. This catches name-only merging and silent shadowing. Because the fixture exposes one upstream identity, cross-server origin disambiguation remains a separate federation test. The UI fixture includes a fixed HTML sentinel and CSP metadata. Task fixture IDs are deterministic and suitable only for conformance testing.

## What is included

- A single Go executable with `run`, `fixture`, `authority`, `list`, and `version` commands.
- A deterministic mock MCP upstream implementing core protocol, Tasks, Skills, Events poll, and MCP Apps test paths. The fixture tool `unsafe_write` records a side effect and drops the connection for ROUTE-02. `stream_sse` emits a deterministic SSE stream for CORE-07. `ssrf_redirect` issues HTTP 307 toward a loopback trap for ROUTE-01. `header_probe` advertises `x-mcp-header` `Region` for CORE-11.
- A fixture control API exposing per-method and per-tool call counters, plus per-nonce side-effect counts, SSE cancellation/write counters, SSRF trap hits and selected inbound header observations. Negative tests use it to prove rejected requests did not reach the upstream, that a dropped non-idempotent call was not replayed, that client disconnect cancelled the upstream stream, that unapproved redirects were not followed, and that unapproved headers were not forwarded.
- Optional harness hook executables for OBS-03 and OPS-01. See [docs/hooks.md](docs/hooks.md). Missing hooks are `SKIP`, never `PASS`.
- JSON and JUnit XML reports. Reports contain no bearer tokens or request bodies.
- A machine-readable test catalogue (`emgp-conformance list --json`) for CI and test orchestration.

## Build

Go 1.22 or later is required. There are no third-party Go modules.

```bash
go test ./...
go test -race ./...
go vet ./...
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -o bin/emgp-conformance ./cmd/emgp-conformance
```

Or use `make build test vet`; the build target creates `bin/` automatically.

## Run against a gateway

### 1. Start the fixture upstream

```bash
./bin/emgp-conformance fixture --listen 127.0.0.1:8091
```

The fixture exposes:

- `POST /mcp` — MCP endpoint.
- `GET /__control/stats` — test-only method/tool invocation counters, per-nonce side-effect counts, connection-drop count, SSE cancellation/write counters, SSRF trap hits and last-request header observations used by CORE-11.
- `POST /__control/reset` — reset counters.

The fixture is intentionally unauthenticated and binds to loopback by default. If a gateway runs in another network namespace, explicitly bind to an interface reachable from that isolated test network; do not publish it to the internet or connect it to production data.

### 2. Start the local OAuth test authority (for identity tests)

The bundled authority is a test dependency, not a production identity service. It creates separate issuers, signing keys and client registrations for the enterprise IdP (`/idp`) and MCP authorization server (`/as`). The gateway should trust the MCP authorization-server issuer and its JWKS. It must not accept the enterprise ID-JAG issuer as a resource-token issuer.

```bash
export EMGP_AUTH_CLIENT_SECRET='local-as-client-secret'
export EMGP_AUTH_IDP_CLIENT_SECRET='local-idp-client-secret'
./bin/emgp-conformance authority \
  --listen 127.0.0.1:8092 \
  --issuer http://127.0.0.1:8092/as \
  --audience http://127.0.0.1:8080/mcp \
  --client-id emgp-resource-server-client \
  --client-secret-env EMGP_AUTH_CLIENT_SECRET \
  --idp-client-id emgp-enterprise-idp-client \
  --idp-client-secret-env EMGP_AUTH_IDP_CLIENT_SECRET
```

The authority publishes RFC 8414 Authorization Server Metadata and JWKS at the path formed by inserting the well-known segment between the host and issuer path. Its test authorization server is constrained to the configured canonical resource and rejects missing, repeated or different `resource` values. The HTTP scheme shown here is a loopback-only development exception; non-loopback authority deployments require HTTPS:

```text
http://127.0.0.1:8092/.well-known/oauth-authorization-server/as
http://127.0.0.1:8092/as/jwks.json
http://127.0.0.1:8092/.well-known/oauth-authorization-server/idp
http://127.0.0.1:8092/idp/jwks.json
```

Test ID Tokens are generated through the local `/__admin/id-token` hook; this is not a browser-based OIDC login flow.

For container or remote test networks, bind only to a private test network, set `EMGP_AUTH_ADMIN_TOKEN`, and provide `--tls-cert` and `--tls-key`. Non-loopback binds without both an admin token and TLS are refused. Never expose the token-mint admin endpoints to an untrusted network.

### 3. Configure the gateway under test

Using the gateway's own supported administration mechanism, register a dedicated test logical server that routes to:

```text
http://<fixture-host-reachable-from-the-gateway>:8091/mcp
```

Expose that logical server to the runner at `gateway.endpoint`. The fixture host name must resolve from the gateway's network namespace, not merely from the runner's machine. Keep the test route isolated from production routes and policies.

The runner does not create this route. That is intentional: EMGP must remain vendor-neutral and must not invent a universal gateway management API.

### 4. Configure and execute

Edit `examples/local-config.json` and set the gateway endpoint. For a gateway requiring an existing bearer token, configure `EMGP_TEST_TOKEN` outside the JSON file.

The runner rejects non-loopback HTTP gateway and test-authority URLs by default because MCP bearer tokens and OAuth client credentials must not be sent over an untrusted clear-text connection. For a fully isolated test network only, `gateway.allow_insecure_http` and `auth.allow_insecure_http` are explicit opt-ins; keep both false outside disposable test environments.

For local identity tests, set `auth.enabled` to `true`, and configure `auth.authority_url`, `auth.issuer`, `auth.audience`, the MCP authorization-server `auth.client_id` / `auth.client_secret_env`, and `auth.required_scope`. EMA can use separate optional `auth.idp_client_id` / `auth.idp_client_secret_env` credentials; when omitted, it falls back to the MCP client settings. The audience must exactly match the canonical protected resource identifier. Add the identity test IDs to `run.include`:

```json
{
  "auth": {
    "enabled": true,
    "authority_url": "http://127.0.0.1:8092",
    "issuer": "http://127.0.0.1:8092/as",
    "audience": "http://127.0.0.1:8080/mcp",
    "client_id": "emgp-resource-server-client",
    "client_secret_env": "EMGP_AUTH_CLIENT_SECRET",
    "idp_client_id": "emgp-enterprise-idp-client",
    "idp_client_secret_env": "EMGP_AUTH_IDP_CLIENT_SECRET",
    "admin_token_env": "EMGP_AUTH_ADMIN_TOKEN",
    "required_scope": "mcp:read"
  },
  "run": {
    "include": ["AUTHN-00", "AUTHN-08", "AUTHN-01", "AUTHN-02", "AUTHN-03", "AUTHN-04", "AUTHN-05", "AUTHN-06", "AUTHN-07", "AUTHZ-CC-01", "AUTHZ-CC-02", "AUTHZ-EMA-01", "AUTHZ-EMA-02", "AUTHZ-EMA-03", "AUTHZ-EMA-04", "AUTHZ-EMA-05"]
  }
}
```

Keep both `EMGP_AUTH_CLIENT_SECRET` and `EMGP_AUTH_IDP_CLIENT_SECRET` in the environment (or configure the same client/secret for both test roles). The `auth.resource_metadata_url` setting is optional; when omitted, the runner derives the RFC 9728 well-known path from `gateway.endpoint`.

```bash
export EMGP_AUTH_CLIENT_SECRET='local-as-client-secret'
export EMGP_AUTH_IDP_CLIENT_SECRET='local-idp-client-secret'
./bin/emgp-conformance run --config examples/local-config.json
```

Configure the gateway's MCP resource-server verifier to trust the authority's `/as` issuer and `/as/jwks.json`, validate the exact resource audience, and enforce the required scope on `expectations.protected_tool`. The test authority issues both user and machine credentials for this test resource.

The EMA test executes the two token-exchange legs: `/idp/token` validates the ID Token's issuer, signature, subject, expiry, audience and multi-audience `azp` binding, then issues an ID-JAG for the MCP authorization server/resource; `/as/token` validates the ID-JAG and exchanges it for a resource-bound access token. The identity client and MCP resource-server client are separate registrations. The test authority issues only for its configured canonical resource and rejects missing, repeated or different `resource` values. The gateway receives only the access token. A real deployment must configure the IdP trust relationship and local policy in its actual MCP authorization server; the fixture does not provision those settings.

To enable cross-principal task and Events cursor isolation, provide a different second test identity:

```bash
export EMGP_OTHER_PRINCIPAL_TOKEN='other-test-token'
```

Set `expectations.expect_cross_principal_task_denied` and/or `expectations.expect_cross_principal_event_denied` to `true` in the JSON configuration. The secondary token must represent a principal distinct from the primary identity; using the same token causes the relevant check to be skipped.

The selected tests run sequentially. JSON and JUnit reports are written to the configured paths. The command exits non-zero on a failed test or test-runner error. A report with skipped tests is marked `incomplete` rather than `passed`.

## Configuration reference

| Property | Purpose |
|---|---|
| `gateway.endpoint` | Logical MCP endpoint exposed by the gateway |
| `gateway.allow_insecure_http` | Explicitly permits non-loopback HTTP gateway/fixture URLs for an isolated test network only |
| `gateway.protocol_version` | Protocol revision under test; defaults to `2026-07-28` |
| `gateway.bearer_token_env` | Environment variable containing the primary bearer token |
| `gateway.secondary_bearer_token_env` | Environment variable containing the second principal token for TASK-02 and EVENT-02 |
| `gateway.headers` | Additional non-identity HTTP headers |
| `gateway.replica_endpoints` | Direct endpoint for each gateway replica; at least two enables CORE-03 |
| `fixture.control_url` | Fixture control API base URL, e.g. `http://127.0.0.1:8091/__control` |
| `auth.enabled` | Enables OIDC/JWKS, access-token, Client Credentials and EMA tests |
| `auth.authority_url` | Base URL of the local test authority, without `/as` or `/idp` |
| `auth.allow_insecure_http` | Explicitly permits non-loopback HTTP identity endpoints for an isolated test network only |
| `auth.allow_insecure_http` | Explicitly permits non-loopback HTTP identity endpoints for an isolated test network only |
| `auth.issuer` | Exact MCP authorization-server issuer identifier |
| `auth.audience` | Canonical protected MCP resource URI; must match the token `resource` and `aud` |
| `auth.resource_metadata_url` | Optional RFC 9728 resource metadata URL; otherwise derived from the gateway endpoint path |
| `auth.client_id` / `auth.client_secret_env` | Pre-registered MCP authorization-server OAuth client and secret environment variable |
| `auth.idp_client_id` / `auth.idp_client_secret_env` | Optional separate enterprise IdP OAuth client and secret environment variable; defaults to the MCP client settings |
| `auth.admin_token_env` | Optional environment variable protecting authority token-mint endpoints |
| `auth.required_scope` | Scope required by the gateway for `expectations.protected_tool` |
| `expectations.server_info_name` | Expected logical identity in response `_meta` |
| `expectations.require_server_info` | Require `io.modelcontextprotocol/serverInfo` in result `_meta` |
| `expectations.required_capability_paths` | Dot paths required under discover result `capabilities` |
| `expectations.protected_tool` | Protected tool name for anonymous invocation test |
| `expectations.expect_anonymous_protected_tool_denied` | Enables AUTHZ-01 when true |
| `expectations.expect_cross_principal_task_denied` | Enables TASK-02 when true and two distinct tokens are present |
| `expectations.expect_cross_principal_event_denied` | Enables EVENT-02 when true and two distinct tokens are present |
| `expectations.allow_missing_protocol_header_legacy` | Skips CORE-14 when the route intentionally accepts compatible legacy clients |
| `expectations.maximum_request_bytes` | Documented request limit for CORE-06; zero disables it |
| `expectations.revocation_bound` | Declared revocation-latency duration for AUTHZ-06, for example `0s` or `2s`; empty skips the test |
| `hooks.audit_on_failure` | Declared audit fail-safe mode for OBS-03: `fail_open` or `fail_closed` |
| `hooks.audit_fail_command_env` | Env var naming an absolute executable that makes the audit sink fail |
| `hooks.audit_restore_command_env` | Env var naming an absolute executable that restores the audit sink |
| `hooks.config_reload_invalid_command_env` | Env var naming an absolute executable that triggers a reload of invalid configuration |
| `hooks.policy_unavailable_command_env` | Env var naming an absolute executable that makes the policy engine unavailable |
| `hooks.policy_restore_command_env` | Env var naming an absolute executable that restores the policy engine |
| `run.include` / `run.exclude` | Test IDs to include or exclude |
| `run.report_path` / `run.junit_path` | JSON and optional JUnit output paths |

## Test status semantics

- `PASS` — implemented assertion passed with recorded evidence.
- `FAIL` — the gateway contradicted the assertion.
- `ERROR` — the runner could not complete or verify the test.
- `SKIP` — prerequisite missing or test not automated in this suite release.

Only `PASS` contributes to passing conformance evidence. A skipped or unimplemented test is never a pass. The overall outcome is `selected-tests-passed` rather than `passed`, because a selected subset cannot certify the whole EMGP profile.

## Automated coverage in v0.3.0

The catalogue now contains 51 tests: 19 automated, 26 conditional and 6 planned. Automation status is checked against registered runner handlers in CI.

| Test | Status | Assertion |
|---|---|---|
| CORE-01 | Automated | Unsupported protocol revision returns HTTP 400 / `-32022` without upstream execution |
| CORE-02 | Automated | `server/discover` version, capabilities, cache hints and identity metadata |
| CORE-03 | Conditional | Independent stateless requests across configured gateway replicas |
| CORE-04 | Automated | JSON-RPC ID, result discriminator and tool payload fidelity |
| CORE-05 | Automated | `Mcp-Method` mismatch rejected before upstream execution |
| CORE-06 | Conditional | Configured request-size boundary |
| CORE-07 | Automated | SSE framing and heartbeat forwarding; first paced event is not withheld; client disconnect cancels upstream |
| CORE-08 | Automated | MRTR input request and response preservation |
| CORE-11 | Automated | `x-mcp-header` `Region` forwarded as `Mcp-Param-Region`; unapproved, hop-by-hop and session headers must not reach upstream; a disagreeing parameter header must not override the argument |
| CORE-13 | Automated | `MCP-Protocol-Version` header/body mismatch rejected |
| CORE-14 | Conditional | Missing protocol header rejected on a modern-only route |
| CORE-15 | Automated | Missing `Mcp-Method` rejected |
| CORE-16 | Automated | Missing `Mcp-Name` on `tools/call` rejected |
| CORE-17 | Automated | `Mcp-Name` / tool-name mismatch rejected |
| CORE-18 | Automated | `Mcp-Name` / resource-URI mismatch on `resources/read` rejected |
| AUTHZ-01 | Conditional | Anonymous direct invocation of a protected tool denied |
| AUTHZ-03 | Conditional | After a harness policy-engine fault, `tools/call` echo is denied and does not reach upstream |
| AUTHZ-06 | Conditional | After RFC 7009 revoke at the test authority, the same token is denied within `expectations.revocation_bound` |
| AUTHN-00 | Conditional | RFC 8414 OAuth metadata and separate IdP/authorization-server JWKS consistency |
| AUTHN-08 | Conditional | RFC 9728 protected-resource metadata and authorization-server issuer binding |
| AUTHN-01 | Conditional | Valid audience-bound token accepted; inbound bearer not passed through unchanged |
| AUTHN-02 | Conditional | Expired token denied with 401 before upstream execution |
| AUTHN-03 | Conditional | Wrong issuer denied before upstream execution |
| AUTHN-04 | Conditional | Wrong audience denied before upstream execution |
| AUTHN-05 | Conditional | Insufficient scope denied with 403 before upstream execution |
| AUTHN-06 | Conditional | Invalid JWT signature denied before upstream execution |
| AUTHN-07 | Conditional | Unknown signing key ID denied before upstream execution |
| AUTHZ-CC-01 | Conditional | OAuth Client Credentials produces a resource-bound machine principal |
| AUTHZ-CC-02 | Conditional | Incorrect client secret rejected as `invalid_client` |
| AUTHZ-EMA-01 | Conditional | Valid ID-JAG exchanged for an access token preserving user/client/resource context |
| AUTHZ-EMA-02 | Conditional | Invalid ID-JAG audience, client and resource bindings rejected |
| AUTHZ-EMA-03 | Conditional | Raw ID-JAG rejected at resource endpoint; MCP access token required |
| AUTHZ-EMA-04 | Conditional | Enterprise IdP rejects expired/wrong-issuer/wrong-audience ID Tokens and invalid multi-audience `azp` |
| AUTHZ-EMA-05 | Conditional | MCP authorization server requires ID-JAG `jti` and `iat` claims |
| TASK-01 | Automated | Task creation, immediate retrieval, update, completed result, cancellation and task-ID routing headers |
| TASK-02 | Conditional | Cross-principal access to an owner's task denied before upstream execution |
| SKILL-01 | Automated | URI-scoped identity, duplicate-name preservation, `skills/get` consistency, digest and size verification |
| SKILL-02 | Automated | Traversal URI rejected before upstream `resources/read` |
| APP-01 | Automated | Tool/UI association and UI resource content, MIME type and CSP metadata fidelity |
| EVENT-01 | Automated | Events capability, descriptors, null-cursor bootstrap, bounded poll pages, cursor progression and payload fidelity |
| EVENT-02 | Conditional | Cross-principal event cursor reuse denied before upstream history access |
| ROUTE-01 | Automated | `ssrf_redirect` reaches the fixture; HTTP 307 toward the unapproved loopback trap is not followed |
| ROUTE-02 | Automated | Non-idempotent `unsafe_write` reaches upstream once; the fixture drops the connection after the side effect and a replay fails the test |
| OBS-03 | Conditional | After a harness audit-sink fault, client-visible success matches the declared `fail_open` or `fail_closed` mode |
| OPS-01 | Conditional | After a harness invalid-config reload, last-known-good echo serving continues |

Events push and webhook delivery, `private_key_jwt` client authentication, browser SSO/SAML, multi-tenant EMA trust, signing-key rollover, Server Cards, advanced `subscriptions/listen` and cache isolation remain planned or outside this release. Operational fault injection for OBS-03, OPS-01 and AUTHZ-03 uses harness-provided hook executables; AUTHZ-06 uses the test authority's RFC 7009/7662 endpoints. See [docs/hooks.md](docs/hooks.md). The Events fixture advertises poll delivery only; it does not claim push or webhook support. Their absence is explicit; opaque forwarding alone does not qualify as extension conformance.

## Important protocol details exercised

1. Every modern Streamable HTTP POST includes `MCP-Protocol-Version`, matching `_meta["io.modelcontextprotocol/protocolVersion"]`.
2. Every request includes `Mcp-Method` matching the JSON-RPC method.
3. `tools/call`, `resources/read`, and `prompts/get` include `Mcp-Name` matching `params.name` or `params.uri`.
4. The Tasks extension additionally uses `Mcp-Name: <taskId>` for `tasks/get`, `tasks/update`, and `tasks/cancel` to support task-aware routing.
5. Skills are identified by the pair of the originating server identity and the skill URI; a name alone is not unique.
6. A skill resource's content must match its published digest and byte size.
7. MCP Apps HTML uses `text/html;profile=mcp-app`; the gateway preserves resource metadata, while the host renders and sandboxes it.
8. Events poll cursors are opaque and must be preserved. EMGP additionally binds event-history access to the authenticated principal; the fixture advertises poll delivery only.
9. Tool parameters annotated with `x-mcp-header` are mirrored as `Mcp-Param-{Name}`. Unapproved, hop-by-hop and gateway-owned session headers must not reach upstream, and a client parameter header must not override the corresponding argument.

## Verification

- `go test ./...` — unit and end-to-end integration tests.
- `go test -race ./...` — race detector.
- `go vet ./...` — static analysis.
- `go build` with `CGO_ENABLED=0` — static Linux AMD64 binary.
- Integration tests use a strict reference gateway shim that validates protocol headers, task-specific routing headers, path traversal rejection, and per-principal task/event denial.

These checks validate the runner, fixture and reference shim. They do not certify a third-party gateway; a target gateway must be configured and tested separately.

## Identity-test boundaries

- **Test authority:** the local authority generates short-lived RS256 test tokens and publishes RFC 8414 OAuth Authorization Server Metadata and JWKS for two distinct issuers. The IdP client and MCP authorization-server client can have different IDs and secrets. It is not production software. Admin token-mint endpoints are loopback-only by default; non-loopback binds require both TLS and an admin token.
- **JWT access tokens:** the gateway is tested as a resource-server enforcement point: issuer, resource audience, expiry, signing key and scope must be validated. The test only verifies that the inbound token is not forwarded unchanged; an independently audience-bound upstream token is not treated as a passthrough failure.
- **Client Credentials:** tests use `client_secret_basic`; `private_key_jwt` and secret/key rotation remain unimplemented. The ext-auth repository landing page and the pinned specification path have carried inconsistent maturity labels, so this suite pins the `2026-07-28` document and tests its declared behavior rather than treating a repository summary label as definitive.
- **EMA:** the test exercises the full server-side ID Token → ID-JAG → MCP access-token sequence. The IdP validates the ID Token issuer, signature, expiry, `aud` and multi-audience `azp` binding; the MCP authorization server validates the ID-JAG signature, `typ`, issuer, authorization-server audience, OAuth client binding, resource, subject, `jti`, `iat` and expiry. The suite does not perform browser SSO, SAML, external IdP administration, production policy evaluation or multi-tenant issuer/tenant trust. ID-JAG `jti` replay prevention is not yet implemented; presence and format are validated, but used IDs are not persisted as one-time assertions.
- **Revocation:** AUTHZ-06 revokes a minted access token at the test authority (RFC 7009) and requires the gateway to deny it within `expectations.revocation_bound`, typically by consulting RFC 7662 introspection. A stateless JWT verifier that ignores revocation fails. ID-JAG replay prevention, `private_key_jwt` and JWKS rollover remain unimplemented.

## Extension-test boundaries

- **Tasks:** Tests cover request/response fidelity and required routing metadata. TASK-02 adds an enterprise principal-binding check. Actual task durability across upstream process restart requires a dedicated persistent-store fixture and remains future work.
- **Skills:** Tests verify manifest, content and duplicate-name fidelity plus a traversal denial path. They do not scan for malware, classify instruction content or verify host-side approval/materialisation behaviour.
- **MCP Apps:** Tests verify metadata and resource fidelity. They do not run a browser, evaluate CSP enforcement or simulate iframe-originated actions; those are host responsibilities and require an app-host harness.
- **Events:** The Events extension remains Beta. v0.2.0 tests poll delivery and principal-bound cursor access against the pinned Beta schema; push and webhook must be tested independently. Webhook tests need a controllable HTTPS receiver and egress/SSRF environment.
- **EMA and OAuth Client Credentials:** The local authority exercises the two-stage EMA exchange and machine Client Credentials flow. It is a deterministic test implementation; production issuer policy, SSO, key management, replay prevention, revocation and audit integrations must be evaluated separately.

## Extending the suite

New checks should be isolated black-box test functions and added to `internal/suite/catalog.go`. Every test should identify its profile requirement, fixture prerequisites, expected external behaviour, negative side-effect assertion and evidence. Never turn a planned test into a pass merely because the relevant MCP method is forwarded.

Faults that cannot be produced over the MCP endpoint use the hook adapter in [docs/hooks.md](docs/hooks.md): the harness names environment variables that hold absolute paths of executables. Interpretations of ROUTE-02, OBS-03, OPS-01, AUTHZ-03, AUTHZ-06, CORE-11, CORE-07 and ROUTE-01 that are not settled in EMGP 0.3.0 are recorded in PROFILE-GAPS as draft, non-normative text.

## References

- [MCP 2026-07-28 Streamable HTTP specification](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/transports/streamable-http.mdx)
- [MCP 2026-07-28 Discovery specification](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/server/discover.mdx)
- [MCP Tasks extension, 2026-07-28](https://modelcontextprotocol.github.io/ext-tasks/specification/2026-07-28/tasks.html)
- [MCP Skills extension, Beta](https://skills.extensions.modelcontextprotocol.io/specification/beta/skills)
- [MCP Apps specification, 2026-01-26](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx)
- [MCP Events extension repository](https://github.com/modelcontextprotocol/ext-events/blob/main/specification/beta/events/events.mdx)
- [MCP authorization specification, 2026-07-28](https://github.com/modelcontextprotocol/modelcontextprotocol/tree/main/docs/specification/2026-07-28/basic/authorization)
- [OAuth 2.0 Authorization Server Metadata (RFC 8414)](https://www.rfc-editor.org/rfc/rfc8414)
- [OAuth 2.0 Protected Resource Metadata (RFC 9728)](https://www.rfc-editor.org/rfc/rfc9728)
- [OAuth 2.0 Token Exchange (RFC 8693)](https://www.rfc-editor.org/rfc/rfc8693)
- [JWT Profile for OAuth 2.0 Client Authentication and Authorization Grants (RFC 7523)](https://www.rfc-editor.org/rfc/rfc7523)
- [OAuth 2.0 Resource Indicators (RFC 8707)](https://www.rfc-editor.org/rfc/rfc8707)
- [Enterprise-Managed Authorization](https://github.com/modelcontextprotocol/ext-auth/blob/main/specification/stable/enterprise-managed-authorization/2026-07-28/enterprise-managed-authorization.mdx)
- [Identity Assertion JWT Authorization Grant (IETF draft)](https://datatracker.ietf.org/doc/draft-ietf-oauth-identity-assertion-authz-grant/)
- [OAuth Client Credentials extension](https://github.com/modelcontextprotocol/ext-auth/blob/main/specification/stable/oauth-client-credentials/2026-07-28/oauth-client-credentials.mdx)

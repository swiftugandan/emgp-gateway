# EMGP Conformance Suite 0.3.0 — verification record

**Verification date:** 2026-12-06  
**MCP protocol baseline:** `2026-07-28`  
**Target profile:** EMGP `0.3.0`

## Automated checks

| Command/check | Result | Notes |
|---|---|---|
| `gofmt` source check | Pass | No unformatted Go source |
| `go test -count=1 ./...` | Pass | Unit and integration tests |
| `go test -race -count=1 ./...` | Pass | Race detector enabled |
| `go vet ./...` | Pass | Static analysis |
| Core protocol reference-shim integration | Pass | Retained from v0.1.0 |
| Extension reference-shim integration | Pass | Tasks, Skills, Apps and Events poll |
| Authentication/reference-gateway integration | Pass | 16 selected authentication and authorization cases |
| RFC 8414 metadata path tests | Pass | Well-known path inserted before issuer path; legacy appended path rejected |
| Separate issuer/JWKS validation | Pass | IdP and MCP authorization server use distinct issuers and signing keys |
| RFC 9728 protected-resource metadata | Pass | Exact resource and authorization-server binding |
| OAuth Client Credentials | Pass | `client_secret_basic`, canonical `resource`, machine principal |
| EMA server-side exchange | Pass | ID Token → ID-JAG → resource access token, with distinct IdP and AS clients |
| ID Token validation | Pass | Issuer, signature/key, `sub`, `exp`, `iat`, `aud` and multi-audience `azp` |
| ID-JAG validation | Pass | Signature/key, `typ`, issuer, AS audience, client, resource, `sub`, `jti`, `iat`, `exp` |
| Authority admin guard | Pass | Loopback-only without admin token; configured token required for remote admin calls |
| Configured-resource boundary | Pass | Missing, repeated and unconfigured resource values rejected by the local authority |
| Catalogue uniqueness and handler consistency | Pass | 51 unique test IDs; every runnable test has a handler |
| Static Linux AMD64 build | Pass | CGO disabled; stripped static ELF binary |
| CLI version smoke test | Pass | Reports `emgp-conformance 0.3.0` |

## Authentication integration scenarios

The local authority and strict reference gateway shim successfully exercised these test IDs:

- `AUTHN-00`: RFC 8414 Authorization Server Metadata and separate IdP/authorization-server JWKS consistency.
- `AUTHN-08`: RFC 9728 protected-resource metadata identifies the configured resource and trusted authorization-server issuer.
- `AUTHN-01` through `AUTHN-07`: valid token acceptance; expiry, issuer, audience, scope, signature and unknown-key rejection; upstream bearer-token non-passthrough.
- `AUTHZ-CC-01` and `AUTHZ-CC-02`: Client Credentials resource binding and invalid client-secret rejection.
- `AUTHZ-EMA-01` through `AUTHZ-EMA-05`: delegated ID-JAG exchange, negative ID-JAG bindings, raw ID-JAG rejection as a resource token, invalid identity assertion rejection and mandatory ID-JAG claim validation.

The positive EMA test uses different OAuth client registrations for the enterprise IdP and MCP authorization server. Its successful ID Token has multiple audiences and a matching `azp`; negative cases cover wrong issuer, wrong audience, expiry, missing `azp` and incorrect `azp`.

## Catalogue coverage

The generated catalogue contains **51 uniquely identified tests**:

| Automation status | Count | Interpretation |
|---|---:|---|
| Automated | 19 | Runnable without extra topology or credentials |
| Conditional | 26 | Implemented; requires configuration, credentials, gateway topology or harness hooks |
| Planned | 6 | Not implemented; emitted as `SKIP`, never `PASS` |

## Interpretation and limitations

These results verify the conformance runner, deterministic test authority, fixtures and reference gateway shim. They do **not** demonstrate that a separately deployed gateway conforms. A target gateway must be configured to trust the authority issuer/JWKS, validate the exact resource audience and enforce the declared scopes, then run these tests against its own public MCP endpoint.

The bundled authority is a loopback-first test dependency. It is not a production IdP or OAuth authorization server. HTTP is used only for local loopback tests; non-loopback binds require TLS, an admin token and an HTTPS issuer. Its administrative token-mint endpoints must never be exposed to untrusted networks.

ROUTE-02, CORE-11, OBS-03, OPS-01, AUTHZ-03, AUTHZ-06, CORE-07 and ROUTE-01 are now executable against this suite's fixture, hook adapter and test authority. OBS-03, OPS-01 and AUTHZ-03 remain `SKIP` unless the harness provides the hook executables documented in `docs/hooks.md`. AUTHZ-06 remains `SKIP` unless `auth.enabled` and `expectations.revocation_bound` are set. CORE-11, CORE-07 and ROUTE-01 need the fixture control API and a route to this suite's fixture; they do not use a harness hook.

The v0.3.0 fixture checks ID-JAG `jti` presence but does not persist consumed identifiers, so one-time replay prevention is not yet covered. It also does not implement `private_key_jwt`, browser SSO, SAML, multi-tenant issuer policy, production key rotation, Events push/webhooks, Server Cards, or independent third-party gateway certification. Access-token RFC 7009/7662 coverage is AUTHZ-06.

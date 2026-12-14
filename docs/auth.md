# Authentication and authorization

emgp-gateway is an OAuth 2.x **resource server**. It does not issue resource tokens. Clients obtain an `at+jwt` from a trusted authorization server (AS) and send it as `Authorization: Bearer`. The gateway validates that token, authorizes scopes, then forwards to the upstream MCP server with a **separate** credential.

This project passes the runnable tests listed in `conformance/expect.d`. It is not a certification.

## Resource-server model

1. Client discovers the resource at `GET /.well-known/oauth-protected-resource{servers[].path}` ([RFC 9728](https://www.rfc-editor.org/rfc/rfc9728.html)).
2. Client obtains an access token from an issuer listed in `authorization_servers`.
3. Client calls `POST {resource}` with `Authorization: Bearer`.
4. Phase 200 authenticates (HTTP headers only). Phase 500 authorizes scopes.
5. The forwarder strips inbound `Authorization` / `Cookie` / `Proxy-Authorization` and applies `servers[].upstream.credential`.

The canonical resource URI is `servers[].resource`. It is not the listen address. Replica 2 may listen on `:8081` while `aud` remains `http://127.0.0.1:8080/mcp`.

Bearer tokens in query strings or cookies are ignored.

## Config

See [config.md](config.md) for the schema. The fields that matter here:

| Field | Role |
|---|---|
| `auth.mode` | `jwt` (default) or `none` |
| `auth.authorization_servers[].issuer` | Exact `iss` match. The IdP issuer (`…/idp`) is not listed and is not trusted for resource tokens |
| `auth.authorization_servers[].jwks_uri` | JWKS URL from config only (no redirects, 1 MiB, TLS except loopback) |
| `auth.accepted_algs` | `RS256`, `ES256` |
| `auth.require_typ` | `at+jwt` |
| `auth.clock_skew` | Applied to `exp`, `nbf`, `iat` |
| `auth.jwks_min_refresh` | Unknown `kid`: one refresh after this interval, then reject. Other keys are never tried |
| `auth.revocation.introspection_url` | RFC 7662 endpoint. Empty disables introspection |
| `auth.revocation.bound` | Maximum time after RFC 7009 revoke until this gateway denies. Positive results are cached for at most this duration |
| `auth.revocation.client_id` / `client_secret_env` / `client_secret_file` | `client_secret_basic` for introspection. Required when the URL is set |
| `servers[].resource` | Audience and RFC 9728 `resource` |
| `servers[].scopes_supported` | Advertised in metadata |
| `servers[].policy` | `default_scopes` plus overrides by tool, prompt, resource-URI prefix, method |
| `servers[].policy.file` | Optional absolute JSON policy document re-read on every authorize. Missing or invalid file is 503 `policy_unavailable` before upstream |
| `servers[].upstream.credential` | `none`, `static`, or `oauth_client_credentials` |

CI uses `static` with runtime-random `EMGP_UPSTREAM_TOKEN` so AUTHN-01 can prove the inbound bearer is not forwarded.

## Token checks

Compact JWS only, max 8 KiB. Stdlib crypto only.

- `alg` in `accepted_algs`. `none` and HMAC algorithms are rejected even if listed.
- `typ` must be exactly `at+jwt`. A raw ID-JAG (`oauth-id-jag+jwt`) is `invalid_token`.
- `kid` must exist in that issuer's JWKS. Unknown `kid` → one rate-limited refresh → reject. No key-fallback.
- `iss` exactly in the trusted list.
- `aud` (string or array) contains `servers[].resource`.
- `exp`, `nbf`, `iat` with `clock_skew`. `sub` required.
- `scope` is space-delimited. `principal_type` is `user` or `client`. `authn_method` is copied when present (`enterprise-managed-authorization` for EMA-derived tokens).
- When `auth.revocation.introspection_url` is set, the gateway POSTs the compact token to that RFC 7662 endpoint after the JWT checks. `active: false`, a missing `active` field, or any introspection error is `invalid_token`. Positive results are cached for at most `auth.revocation.bound`. Errors are not cached.

## Challenges

| Condition | HTTP | RPC | `WWW-Authenticate` |
|---|---|---|---|
| No Bearer | 401 | `-32001` `missing_token` | `Bearer resource_metadata="<url>"` |
| Bad token | 401 | `-32001` `invalid_token` | `error="invalid_token"`, `error_description`, `resource_metadata` |
| Missing scope | 403 | `-32003` `insufficient_scope` | `error="insufficient_scope"`, `scope`, `resource_metadata` |
| Policy source unavailable | 503 | `-32603` `policy_unavailable` | (none) |

Denials are audited with `reason` and `upstream_called=false`. Tokens, `Authorization` headers, bodies, arguments and cursors are not logged.

## IdP outlines

The gateway does not implement an authorization server. Point `auth.authorization_servers` at an AS that issues **RFC 9068** access tokens (`typ=at+jwt`) whose `aud` is `servers[].resource` and whose `scope` includes the route's `default_scopes`.

Vendor notes below are outlines. Anything not confirmed against the vendor's current public docs is marked **unconfirmed**.

### Microsoft Entra ID

Current docs: [Access tokens](https://learn.microsoft.com/en-us/entra/identity-platform/access-tokens), [Claims validation](https://learn.microsoft.com/en-us/entra/identity-platform/claims-validation).

Entra documents JWT access tokens signed with RS256, validated with tenant JWKS, with `aud` equal to the API's App ID URI. **Unconfirmed against Entra's current issuer:** Entra v2 access tokens commonly use JOSE `typ=JWT`, not `at+jwt`. This gateway rejects `typ` other than `at+jwt`. Do not point the gateway at Entra as the resource-token issuer unless you have verified that the tokens you receive have `typ=at+jwt` and a space-delimited `scope` claim. An Entra-backed **enterprise IdP** that exchanges into the MCP AS (EMA) is the path the suite tests; the IdP issuer itself is not trusted for resource tokens.

### Okta

Current docs: [Validate access tokens](https://developer.okta.com/docs/guides/validate-access-tokens/), [API Access Management](https://developer.okta.com/docs/concepts/api-access-management/).

Use a **custom** authorization server (not the org AS; Okta tells you to treat org-AS tokens as opaque). Set the custom AS audience to `servers[].resource`. JWKS comes from the custom AS metadata `jwks_uri` (Okta publishes keys at `…/v1/keys`). **Unconfirmed:** Okta access tokens have been reported to omit `typ=at+jwt`, to use `scp` instead of `scope`, and `cid` instead of `client_id`. This gateway requires `at+jwt` and reads `scope` / `client_id`. Confirm those claims on a token from your custom AS before going live.

### Auth0

Current docs: [Access token profiles](https://auth0.com/docs/secure/tokens/access-tokens/access-token-profiles), [Configure access token profile](https://auth0.com/docs/get-started/apis/configure-access-token-profile), [Validate access tokens](https://auth0.com/docs/secure/tokens/access-tokens/validate-access-tokens).

Auth0 APIs can be set to the **RFC 9068** token profile (`token_dialect`: `rfc9068_profile`). Auth0 documents that this profile uses JOSE `typ=at+jwt` and a `client_id` claim. Set the API identifier (audience) to `servers[].resource`. The default Auth0 token profile uses `typ=JWT` and `azp` instead of `client_id`; that profile will not pass this gateway's `typ` check.

### Keycloak

Current docs: [Server Administration Guide, protocol mappers](https://www.keycloak.org/docs/latest/server_admin/#_protocol-mappers).

Keycloak 26.2+ documents a per-client option **Use "at+jwt" as access token header type** (see [keycloak#19419](https://github.com/keycloak/keycloak/discussions/19419) pointing at that option). Enable it for the client that obtains MCP resource tokens. Add an **Audience** mapper so `aud` contains `servers[].resource`. **Unconfirmed on 26.x user flows:** `client_id` may still be absent (Keycloak uses `azp`); add a claim mapper if you need `client_id`. Confirm `typ`, `aud` and `scope` on a token from your realm before going live.

## Troubleshooting by reason

| `reason` | Typical cause | What to change |
|---|---|---|
| `missing_token` | No `Authorization: Bearer` | Send a header; query/cookie tokens are ignored. See [errors.md#missing_token](errors.md#missing_token) |
| `invalid_token` | Wrong `typ`, untrusted `iss`, wrong `aud`, expired, unknown `kid`, bad signature, revoked, or introspection failed | Mint an `at+jwt` from the trusted AS for `servers[].resource`. Raw ID-JAG is not an access token. A revoke at the AS is denied within `auth.revocation.bound`. See [errors.md#invalid_token](errors.md#invalid_token) |
| `insufficient_scope` | Token `scope` lacks `policy` requirement | Request `mcp:read` (or the override). See [errors.md#insufficient_scope](errors.md#insufficient_scope) |
| `policy_unavailable` | `servers[].policy.file` missing, unreadable or invalid JSON | Restore the policy file. See [errors.md#policy_unavailable](errors.md#policy_unavailable) |

`emgp-gateway validate -c FILE` prints config problems with JSON paths. Inline `"value": "…"` secrets fail validation.

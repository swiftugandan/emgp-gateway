# Implementation adapter hooks

OBS-03, OPS-01 and AUTHZ-03 cannot be exercised by HTTP requests to the MCP
endpoint alone. They need the gateway's test harness to inject a fault: break
the audit sink, attempt to activate an invalid configuration, or make the
policy engine unavailable. This suite does not invent a vendor administration
API. The harness provides ordinary executables and names them through
environment variables.

A missing or empty hook is reported as `SKIP` with a reason. It is never
`PASS`.

## Configuration

| Property | Purpose |
|---|---|
| `hooks.audit_on_failure` | Declared audit fail-safe mode: `fail_open` or `fail_closed`. Required for OBS-03. |
| `hooks.audit_fail_command_env` | Name of an environment variable whose value is an absolute path to an executable that makes the audit sink fail. |
| `hooks.audit_restore_command_env` | Name of an environment variable whose value is an absolute path to an executable that restores the audit sink. |
| `hooks.config_reload_invalid_command_env` | Name of an environment variable whose value is an absolute path to an executable that submits an invalid candidate configuration for activation. |
| `hooks.policy_unavailable_command_env` | Name of an environment variable whose value is an absolute path to an executable that makes the policy engine unavailable. |
| `hooks.policy_restore_command_env` | Name of an environment variable whose value is an absolute path to an executable that restores the policy engine. |

The runner invokes each executable with no arguments, a 15 second timeout, and
the current process environment. Exit status 0 means the fault was applied (or
restored). Any other status is `ERROR`, not `PASS`.

The executable must actually inject the named fault. A no-op command such as
`/bin/true` is a harness defect: `fail_closed` and AUTHZ-03 will `FAIL` because
the request still succeeds, while `fail_open` and OPS-01 can false-pass.

## What a gateway harness must provide

### CORE-07 (no hook)

Route the logical MCP endpoint to this suite's fixture. The fixture tool
`stream_sse` emits `text/event-stream` with a heartbeat comment, JSON-RPC
progress events and a final result. The runner parses SSE, checks that the
first paced event is not withheld, then disconnects (cancellation). The
fixture control API is the oracle for upstream cancellation.

### CORE-11 (no hook)

Route the logical MCP endpoint to this suite's fixture. The fixture tool
`header_probe` advertises `x-mcp-header: "Region"` on `arguments.region`.
The runner sends a matching `Mcp-Param-Region` together with unapproved
headers (`X-Emgp-Injected`, `Mcp-Session-Id`, `TE`, `Proxy-Authorization`).
The fixture must observe `Mcp-Param-Region` equal to the argument and must
not observe the unapproved headers. A later request whose `Mcp-Param-Region`
disagrees with the argument must not apply that injected value upstream.

### ROUTE-01 (no hook)

Route the logical MCP endpoint to this suite's fixture. The fixture starts a
loopback trap on a second port and the tool `ssrf_redirect` returns HTTP 307
toward that trap (including encoded Location values). The trap must observe
zero HTTP requests. The gateway and fixture must share loopback.

### ROUTE-02 (no hook)

Route the logical MCP endpoint to this suite's fixture. The fixture tool
`unsafe_write` records a per-nonce side effect and then drops the TCP
connection without writing an HTTP response. The runner asserts that nonce was
observed exactly once. A gateway that does not forward fails. A gateway that
retries the non-idempotent call fails.

### OBS-03

1. Set `hooks.audit_on_failure` to the mode the gateway is configured with.
2. Provide `EMGP_HOOK_AUDIT_FAIL` (or another name listed in
   `hooks.audit_fail_command_env`) as an executable that makes the next audit
   write fail. How that is done is implementation-specific: chmod a file sink
   the process re-opens, close a collector, or flip a test-only fault flag.
3. Provide a matching restore executable. The runner always invokes restore
   after the faulted request.
4. Keep a previously working `tools/call` echo route. OBS-03 first proves the
   gateway serves, then injects the fault, then checks client-visible
   behaviour against the declared mode.

### OPS-01

1. Provide `EMGP_HOOK_CONFIG_RELOAD_INVALID` (or another name listed in
   `hooks.config_reload_invalid_command_env`) as an executable that triggers a
   reload or activation of a candidate configuration the implementation must
   reject (invalid JSON, failed validation, or otherwise unloadable).
2. Typical mechanisms: overwrite the live config file with invalid JSON and
   send `SIGHUP`, or `POST /admin/v1/reload` after writing a bad file.
3. The invalid candidate, if it were applied, should disrupt the echo route.
   Last-known-good serving is proven by a `tools/call` echo that still
   succeeds with the same payload after the hook returns.

### AUTHZ-03

1. Provide `EMGP_HOOK_POLICY_UNAVAILABLE` (or another name listed in
   `hooks.policy_unavailable_command_env`) as an executable that makes the
   policy engine unavailable: stop the PDP, close its socket, or flip a
   test-only fault flag.
2. Provide a matching restore executable. The runner always invokes restore
   after the faulted request.
3. Keep a previously working `tools/call` echo route. AUTHZ-03 first proves
   the gateway serves, then injects the fault. The subsequent echo must be
   denied and must not reach the upstream fixture.

### AUTHZ-06 (no vendor hook)

AUTHZ-06 does not use a harness executable. Configure `auth.enabled` against
this suite's test authority and set `expectations.revocation_bound` to the
gateway's declared revocation-latency duration (for example `0s` or `2s`).
The runner mints a valid access token, proves it is accepted, revokes it at
the authority's RFC 7009 endpoint, waits for the bound, then retries. The
gateway must consult the authority's RFC 7662 introspection endpoint (or an
equivalent check against that issuer) so the revoked token is denied before
upstream execution. A stateless JWT verifier that ignores revocation fails.

## Example runner fragment

```json
{
  "hooks": {
    "audit_on_failure": "fail_closed",
    "audit_fail_command_env": "EMGP_HOOK_AUDIT_FAIL",
    "audit_restore_command_env": "EMGP_HOOK_AUDIT_RESTORE",
    "config_reload_invalid_command_env": "EMGP_HOOK_CONFIG_RELOAD_INVALID",
    "policy_unavailable_command_env": "EMGP_HOOK_POLICY_UNAVAILABLE",
    "policy_restore_command_env": "EMGP_HOOK_POLICY_RESTORE"
  }
}
```

```bash
export EMGP_HOOK_AUDIT_FAIL=/absolute/path/to/break-audit
export EMGP_HOOK_AUDIT_RESTORE=/absolute/path/to/restore-audit
export EMGP_HOOK_CONFIG_RELOAD_INVALID=/absolute/path/to/reload-invalid
export EMGP_HOOK_POLICY_UNAVAILABLE=/absolute/path/to/break-policy
export EMGP_HOOK_POLICY_RESTORE=/absolute/path/to/restore-policy
```

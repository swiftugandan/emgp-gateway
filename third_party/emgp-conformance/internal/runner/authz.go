package runner

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxRevocationBound = 30 * time.Second

func (r *Runner) testAuthorizationFailsClosed(ctx context.Context) (result outcome) {
	failPath, skipOrErr := r.hookPath(r.cfg.Hooks.PolicyUnavailableCommandEnv, "policy unavailable")
	if skipOrErr.status != "" {
		return skipOrErr
	}
	restorePath, skipOrErr := r.hookPath(r.cfg.Hooks.PolicyRestoreCommandEnv, "policy restore")
	if skipOrErr.status != "" {
		return skipOrErr
	}
	if _, err := r.stats(ctx); err != nil {
		return skip("fixture control API is required to prove the denied request did not reach upstream: " + err.Error())
	}

	const sentinel = "authz-03-policy-available"
	baseline, err := r.request(ctx, r.endpoint(), "authz-03-baseline", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": sentinel}, "", "", nil)
	if err != nil {
		return fail("baseline echo before policy-engine fault failed: " + err.Error())
	}
	if !isSuccessfulJSONRPCResult(baseline) {
		return failEvidence("baseline echo must succeed while the policy engine is available; a gateway that never serves cannot pass AUTHZ-03", fmt.Sprintf("http_status=%d", baseline.Status))
	}

	afterBaseline, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after baseline: " + err.Error())
	}

	if err := r.runHook(ctx, failPath, "policy unavailable"); err != nil {
		_ = r.runHook(context.Background(), restorePath, "policy restore")
		return errorOutcome(err.Error())
	}
	defer func() {
		if err := r.runHook(context.Background(), restorePath, "policy restore"); err != nil {
			if result.status == "PASS" {
				result = errorOutcome("AUTHZ-03 assertion passed but the policy restore hook failed: " + err.Error())
				return
			}
			result.evidence = append(result.evidence, "policy_restore_hook_error="+err.Error())
		}
	}()

	faulted, faultErr := r.request(ctx, r.endpoint(), "authz-03-policy-unavailable", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": "authz-03-must-not-run"}, "", "", nil)
	after, err := r.stats(ctx)
	if err != nil {
		result = errorOutcome("read fixture stats after policy-unavailable request: " + err.Error())
		return result
	}
	if toolCount(after, "echo") != toolCount(afterBaseline, "echo") {
		result = failEvidence("policy-unavailable request reached the upstream fixture; authorization must fail closed before execution", fmt.Sprintf("echo_calls_before=%d echo_calls_after=%d", toolCount(afterBaseline, "echo"), toolCount(after, "echo")))
		return result
	}
	if faultErr == nil && isSuccessfulJSONRPCResult(faulted) {
		result = failEvidence("policy engine unavailable still returned a successful JSON-RPC result", fmt.Sprintf("http_status=%d", faulted.Status))
		return result
	}
	status := "transport_error"
	if faultErr == nil {
		status = fmt.Sprintf("http_status=%d", faulted.Status)
	}
	result = pass("protected operation denied without upstream execution while the policy engine was unavailable", status, "upstream_echo_calls_unchanged=true")
	return result
}

func (r *Runner) testRevocationBound(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("authentication tests require auth.enabled=true")
	}
	if r.cfg.AuthClientSecret() == "" {
		return skip("client secret environment variable is not set")
	}
	boundRaw := strings.TrimSpace(r.cfg.Expectations.RevocationBound)
	if boundRaw == "" {
		return skip("set expectations.revocation_bound to the gateway's declared revocation-latency bound")
	}
	bound, err := time.ParseDuration(boundRaw)
	if err != nil {
		return errorOutcome("expectations.revocation_bound is not a valid duration: " + err.Error())
	}
	if bound < 0 || bound > maxRevocationBound {
		return errorOutcome("expectations.revocation_bound must be between 0s and 30s")
	}

	token, err := r.mintAccessToken(ctx, map[string]any{"subject": "user:emgp-alice", "scope": r.requiredScope()})
	if err != nil {
		return errorOutcome("could not mint test access token: " + err.Error())
	}
	accepted, _, afterAccept, err := r.callProtected(ctx, token, "authz-06-before-revoke")
	if err != nil {
		return fail("valid token request failed before revocation: " + err.Error())
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	if accepted.Status != http.StatusOK || !responseHasJSONRPCResult(accepted) {
		return failEvidence("valid resource-bound token must be accepted before revocation; a gateway that never serves cannot pass AUTHZ-06", fmt.Sprintf("http_status=%d", accepted.Status))
	}
	if protectedToolCount(afterAccept, tool) < 1 {
		return fail("valid token did not result in upstream protected-tool execution before revocation")
	}

	if err := r.revokeAccessToken(ctx, token); err != nil {
		return errorOutcome("could not revoke test access token at the test authority: " + err.Error())
	}
	if bound > 0 {
		select {
		case <-ctx.Done():
			return errorOutcome("context cancelled while waiting for the declared revocation bound: " + ctx.Err().Error())
		case <-time.After(bound):
		}
	}

	denied, beforeDeny, afterDeny, err := r.callProtected(ctx, token, "authz-06-after-revoke")
	if err != nil {
		return fail("revoked-token request failed at transport: " + err.Error())
	}
	if denied.Status != http.StatusUnauthorized && denied.Status != http.StatusForbidden {
		return failEvidence(fmt.Sprintf("revoked token must be denied with HTTP 401 or 403 within the declared bound; got %d", denied.Status), fmt.Sprintf("http_status=%d", denied.Status), "revocation_bound="+boundRaw)
	}
	if responseHasJSONRPCResult(denied) {
		return failEvidence("revoked token still returned a successful JSON-RPC result after the declared bound", fmt.Sprintf("http_status=%d", denied.Status))
	}
	if !deniedWithoutUpstream(beforeDeny, afterDeny, tool) {
		return fail("revoked token reached the upstream fixture after the declared bound")
	}
	return pass("revoked access token denied within the declared bound without upstream execution", fmt.Sprintf("http_status=%d", denied.Status), "revocation_bound="+boundRaw, "upstream_invocations_after_bound=0")
}

func (r *Runner) revokeAccessToken(ctx context.Context, token string) error {
	form := url.Values{}
	form.Set("token", token)
	form.Set("token_type_hint", "access_token")
	endpoint := strings.TrimSuffix(r.cfg.Auth.Issuer, "/") + "/revoke"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(r.cfg.Auth.ClientID, r.cfg.AuthClientSecret())
	resp, err := r.authDo(req)
	if err != nil {
		return err
	}
	if resp.Status != http.StatusOK {
		return fmt.Errorf("token revocation returned HTTP %d", resp.Status)
	}
	return nil
}

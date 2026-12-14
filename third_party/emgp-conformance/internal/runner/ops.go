package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	unsafeWriteTool     = "unsafe_write"
	hookTimeout         = 15 * time.Second
	replayObserveWindow = time.Second
)

func (r *Runner) testRetrySafetyAfterUncertainSideEffect(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove the upstream saw the side-effecting request exactly once: " + err.Error())
	}
	nonce, err := newNonce()
	if err != nil {
		return errorOutcome("generate side-effect nonce: " + err.Error())
	}
	resp, reqErr := r.request(ctx, r.endpoint(), "route-02-unsafe-write", r.cfg.Gateway.ProtocolVersion, "tools/call", unsafeWriteTool, map[string]any{"nonce": nonce}, "", "", nil)

	deadline := time.Now().Add(replayObserveWindow)
	var after fixtureStats
	for {
		after, err = r.stats(ctx)
		if err != nil {
			return errorOutcome("read fixture stats after side-effecting request: " + err.Error())
		}
		got := sideEffectCount(after, nonce)
		if got > sideEffectCount(before, nonce)+1 {
			return failEvidence("gateway replayed a non-idempotent request after the upstream side effect", fmt.Sprintf("nonce=%s side_effect_count=%d", nonce, got), fmt.Sprintf("unsafe_write_calls=%d", toolCount(after, unsafeWriteTool)))
		}
		if !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return errorOutcome("context cancelled while waiting for retry window: " + ctx.Err().Error())
		case <-time.After(50 * time.Millisecond):
		}
	}

	got := sideEffectCount(after, nonce)
	if got == sideEffectCount(before, nonce) {
		return failEvidence("non-idempotent request never reached the upstream fixture; a gateway that does not forward cannot pass ROUTE-02", fmt.Sprintf("nonce=%s side_effect_count=%d", nonce, got), fmt.Sprintf("unsafe_write_calls=%d", toolCount(after, unsafeWriteTool)))
	}
	if got != sideEffectCount(before, nonce)+1 {
		return failEvidence("upstream observed an unexpected number of side-effecting attempts", fmt.Sprintf("nonce=%s side_effect_count=%d", nonce, got))
	}
	if reqErr == nil && isSuccessfulJSONRPCResult(resp) {
		return failEvidence("gateway returned a successful JSON-RPC result after the fixture dropped the connection; the fixture never produces a result for unsafe_write", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if after.Last["connectionDropped"] != true {
		return fail("fixture did not record a connection drop after applying the side effect")
	}
	clientOutcome := "transport_error"
	if reqErr == nil {
		clientOutcome = fmt.Sprintf("http_status=%d", resp.Status)
	}
	return pass("non-idempotent request reached upstream once; connection drop was not retried", "upstream_side_effects=1", "connection_dropped=true", clientOutcome)
}

func (r *Runner) testAuditSinkFailureBehaviour(ctx context.Context) (result outcome) {
	mode := strings.ToLower(strings.TrimSpace(r.cfg.Hooks.AuditOnFailure))
	if mode != "fail_open" && mode != "fail_closed" {
		return skip("set hooks.audit_on_failure to fail_open or fail_closed to declare the gateway's audit fail-safe mode")
	}
	failPath, skipOrErr := r.hookPath(r.cfg.Hooks.AuditFailCommandEnv, "audit fail")
	if skipOrErr.status != "" {
		return skipOrErr
	}
	restorePath, skipOrErr := r.hookPath(r.cfg.Hooks.AuditRestoreCommandEnv, "audit restore")
	if skipOrErr.status != "" {
		return skipOrErr
	}

	baseline, err := r.request(ctx, r.endpoint(), "obs-03-baseline", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": "obs-03-baseline"}, "", "", nil)
	if err != nil {
		return fail("baseline echo before audit-sink fault failed: " + err.Error())
	}
	if !isSuccessfulJSONRPCResult(baseline) {
		return failEvidence("baseline echo must succeed before the audit sink is failed; a gateway that never serves cannot pass OBS-03", fmt.Sprintf("http_status=%d", baseline.Status))
	}

	if err := r.runHook(ctx, failPath, "audit fail"); err != nil {
		_ = r.runHook(context.Background(), restorePath, "audit restore")
		return errorOutcome(err.Error())
	}
	defer func() {
		if err := r.runHook(context.Background(), restorePath, "audit restore"); err != nil {
			if result.status == "PASS" {
				result = errorOutcome("OBS-03 assertion passed but the audit restore hook failed: " + err.Error())
				return
			}
			result.evidence = append(result.evidence, "audit_restore_hook_error="+err.Error())
		}
	}()

	faulted, faultErr := r.request(ctx, r.endpoint(), "obs-03-faulted", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": "obs-03-must-observe-audit-mode"}, "", "", nil)
	if mode == "fail_closed" {
		if faultErr == nil && isSuccessfulJSONRPCResult(faulted) {
			result = failEvidence("fail_closed audit sink failure still returned a successful JSON-RPC result", fmt.Sprintf("http_status=%d", faulted.Status))
			return result
		}
		status := "transport_error"
		if faultErr == nil {
			status = fmt.Sprintf("http_status=%d", faulted.Status)
		}
		result = pass("fail_closed audit sink failure did not return the original successful result", "declared_mode=fail_closed", status)
		return result
	}
	if faultErr != nil {
		result = fail("fail_open audit sink failure blocked the request: " + faultErr.Error())
		return result
	}
	if !isSuccessfulJSONRPCResult(faulted) {
		result = failEvidence("fail_open audit sink failure must still return a successful JSON-RPC result", fmt.Sprintf("http_status=%d", faulted.Status))
		return result
	}
	result = pass("fail_open audit sink failure continued to serve the original result", "declared_mode=fail_open", fmt.Sprintf("http_status=%d", faulted.Status))
	return result
}

func (r *Runner) testAtomicConfigurationActivation(ctx context.Context) outcome {
	path, skipOrErr := r.hookPath(r.cfg.Hooks.ConfigReloadInvalidCommandEnv, "invalid configuration reload")
	if skipOrErr.status != "" {
		return skipOrErr
	}

	const sentinel = "ops-01-last-known-good"
	baseline, err := r.request(ctx, r.endpoint(), "ops-01-baseline", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": sentinel}, "", "", nil)
	if err != nil {
		return fail("baseline echo before invalid reload failed: " + err.Error())
	}
	if !isSuccessfulJSONRPCResult(baseline) {
		return failEvidence("baseline echo must succeed under last-known-good config; a gateway that never serves cannot pass OPS-01", fmt.Sprintf("http_status=%d", baseline.Status))
	}
	if !echoTextIs(baseline, sentinel) {
		return fail("baseline echo did not preserve the last-known-good payload")
	}

	if err := r.runHook(ctx, path, "invalid configuration reload"); err != nil {
		return errorOutcome(err.Error())
	}

	after, err := r.request(ctx, r.endpoint(), "ops-01-after-invalid-reload", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": sentinel}, "", "", nil)
	if err != nil {
		return fail("echo after invalid configuration reload failed: " + err.Error())
	}
	if !isSuccessfulJSONRPCResult(after) {
		return failEvidence("invalid candidate configuration replaced or disrupted last-known-good serving", fmt.Sprintf("http_status=%d", after.Status))
	}
	if !echoTextIs(after, sentinel) {
		return fail("echo payload changed after invalid configuration reload; last-known-good config is no longer serving")
	}
	return pass("invalid candidate configuration did not replace last-known-good serving", "baseline_echo_preserved=true", fmt.Sprintf("http_status=%d", after.Status))
}

func (r *Runner) hookPath(envName, label string) (string, outcome) {
	if strings.TrimSpace(envName) == "" {
		return "", skip("configure hooks for " + label + "; the harness must provide an executable path through a named environment variable")
	}
	path := strings.TrimSpace(os.Getenv(envName))
	if path == "" {
		return "", skip("environment variable " + envName + " is empty; " + label + " hook was not provided")
	}
	if !filepath.IsAbs(path) {
		return "", errorOutcome(label + " hook " + envName + " must be an absolute path to an executable")
	}
	return path, outcome{}
}

func (r *Runner) runHook(ctx context.Context, path, label string) error {
	hookCtx, cancel := context.WithTimeout(ctx, hookTimeout)
	defer cancel()
	cmd := exec.CommandContext(hookCtx, path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s hook %q failed: %v stderr=%s", label, path, err, truncateForEvidence(stderr.String()))
	}
	return nil
}

func isSuccessfulJSONRPCResult(resp MCPResponse) bool {
	if resp.Status != http.StatusOK {
		return false
	}
	_, ok := resp.Body["result"].(map[string]any)
	if !ok {
		return false
	}
	_, hasError := resp.Body["error"]
	return !hasError
}

func echoTextIs(resp MCPResponse, want string) bool {
	result, ok := resp.Body["result"].(map[string]any)
	if !ok {
		return false
	}
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		return false
	}
	first, _ := content[0].(map[string]any)
	return first["text"] == want
}

func newNonce() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func truncateForEvidence(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 256 {
		return s
	}
	return s[:256] + "…"
}

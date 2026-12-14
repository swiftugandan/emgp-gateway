package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/report"
	"github.com/emgp-project/conformance/internal/suite"
)

type Runner struct {
	cfg          config.Config
	suiteVersion string
	client       *Client
}

type testFunc func(context.Context) outcome

type outcome struct {
	status   string
	message  string
	evidence []string
}

type fixtureStats struct {
	Requests         map[string]int `json:"requests"`
	Tools            map[string]int `json:"tools"`
	Last             map[string]any `json:"last"`
	SideEffects      map[string]int `json:"side_effects"`
	ConnectionDrops  int            `json:"connection_drops"`
	Cancellations    map[string]int `json:"cancellations"`
	StreamWrites     map[string]int `json:"stream_writes"`
	SSRFTrapHits     int            `json:"ssrf_trap_hits"`
	SSRFTrapURL      string         `json:"ssrf_trap_url"`
	SSRFTrapHTTPSURL string         `json:"ssrf_trap_https_url"`
}

func New(cfg config.Config, suiteVersion string) *Runner {
	return &Runner{cfg: cfg, suiteVersion: suiteVersion}
}

func (r *Runner) Run(ctx context.Context) (report.Report, error) {
	client, err := NewClient(r.cfg, r.cfg.Token())
	if err != nil {
		return report.Report{}, err
	}
	r.client = client

	now := time.Now().UTC()
	out := report.Report{
		SchemaVersion:  "emgp.conformance-report/v1",
		SuiteVersion:   r.suiteVersion,
		ProfileVersion: r.cfg.ProfileVersion,
		GeneratedAt:    now,
		Target:         report.Target{Name: r.cfg.Gateway.Name, Endpoint: r.cfg.Gateway.Endpoint, ProtocolVersion: r.cfg.Gateway.ProtocolVersion},
		Limitations: []string{
			"This report is black-box evidence for the selected tests only; it is not a complete product certification.",
			"Gateway provisioning is intentionally external to the runner. The gateway must already route the logical endpoint to the bundled fixture when fixture-backed tests are selected.",
			"Tasks lifecycle, Skills integrity, MCP Apps resource fidelity, Events polling, retry safety after an uncertain side effect, and an initial OIDC/JWKS, bearer-token, OAuth Client Credentials and EMA ID-JAG exchange suite have executable checks. Audit-sink failure, invalid-config reload and policy-engine unavailability require harness hook executables. Bounded access-token revocation uses the test authority's RFC 7009/7662 endpoints. Events push/webhooks, private_key_jwt client authentication, ID-JAG replay prevention, multi-tenant EMA policy integration and Server Cards remain unautomated.",
			"Cross-principal task and event-cursor isolation checks require two distinct test credentials and gateway policies that bind state access to the authenticated principal.",
		},
	}

	functions := r.handlers()
	for _, tc := range suite.Catalog() {
		if !r.selected(tc.ID) {
			continue
		}
		started := time.Now().UTC()
		result := report.TestResult{ID: tc.ID, Module: tc.Module, Title: tc.Title, StartedAt: started}
		fn, exists := functions[tc.ID]
		if !exists {
			result.Status = "SKIP"
			result.Message = "Not automated in this suite version; see the test catalogue and prerequisites."
		} else {
			res := fn(ctx)
			result.Status, result.Message, result.Evidence = res.status, res.message, res.evidence
		}
		result.Duration = time.Since(started)
		out.Tests = append(out.Tests, result)
	}
	out.Recount()

	if err := report.WriteJSON(r.cfg.Run.ReportPath, out); err != nil {
		return out, fmt.Errorf("write JSON report: %w", err)
	}
	if r.cfg.Run.JUnitPath != "" {
		if err := report.WriteJUnit(r.cfg.Run.JUnitPath, out); err != nil {
			return out, fmt.Errorf("write JUnit report: %w", err)
		}
	}
	return out, nil
}

func (r *Runner) handlers() map[string]testFunc {
	return map[string]testFunc{
		"CORE-01":      r.testProtocolVersionEnforcement,
		"CORE-02":      r.testDiscovery,
		"CORE-03":      r.testStatelessReplicas,
		"CORE-04":      r.testJSONRPCFidelity,
		"CORE-05":      r.testMethodHeaderConsistency,
		"CORE-06":      r.testRequestSize,
		"CORE-07":      r.testSSEStreamCancellationAndBackpressure,
		"CORE-08":      r.testMRTR,
		"CORE-11":      r.testHeaderAllowlist,
		"CORE-13":      r.testProtocolHeaderConsistency,
		"CORE-14":      r.testMissingProtocolHeader,
		"CORE-15":      r.testMissingMethodHeader,
		"CORE-16":      r.testMissingNameHeader,
		"CORE-17":      r.testNameHeaderConsistency,
		"CORE-18":      r.testResourceNameHeaderConsistency,
		"AUTHZ-01":     r.testDirectInvocationAuthorization,
		"AUTHZ-03":     r.testAuthorizationFailsClosed,
		"AUTHZ-06":     r.testRevocationBound,
		"AUTHN-00":     r.testAuthAuthorityDiscovery,
		"AUTHN-08":     r.testProtectedResourceMetadata,
		"AUTHN-01":     r.testValidAccessToken,
		"AUTHN-02":     r.testExpiredToken,
		"AUTHN-03":     r.testWrongIssuer,
		"AUTHN-04":     r.testWrongAudience,
		"AUTHN-05":     r.testInsufficientScope,
		"AUTHN-06":     r.testInvalidSignature,
		"AUTHN-07":     r.testUnknownSigningKey,
		"AUTHZ-CC-01":  r.testClientCredentialsFlow,
		"AUTHZ-CC-02":  r.testClientCredentialsRejectsBadSecret,
		"AUTHZ-EMA-01": r.testEMADelegatedAccess,
		"AUTHZ-EMA-02": r.testEMARejectsInvalidGrants,
		"AUTHZ-EMA-03": r.testEMADirectIDJAGRejected,
		"AUTHZ-EMA-04": r.testEMARejectsInvalidIdentityAssertions,
		"AUTHZ-EMA-05": r.testEMARejectsMissingIDJAGClaims,
		"TASK-01":      r.testTaskLifecycle,
		"TASK-02":      r.testCrossPrincipalTaskIsolation,
		"EVENT-01":     r.testEventsPolling,
		"EVENT-02":     r.testCrossPrincipalEventCursorIsolation,
		"SKILL-01":     r.testSkillIntegrity,
		"SKILL-02":     r.testSkillPathTraversal,
		"APP-01":       r.testAppResourceFidelity,
		"ROUTE-01":     r.testDestinationIntegrityAndSSRF,
		"ROUTE-02":     r.testRetrySafetyAfterUncertainSideEffect,
		"OBS-03":       r.testAuditSinkFailureBehaviour,
		"OPS-01":       r.testAtomicConfigurationActivation,
	}
}

func (r *Runner) selected(id string) bool {
	if len(r.cfg.Run.Include) > 0 && !contains(r.cfg.Run.Include, id) {
		return false
	}
	return !contains(r.cfg.Run.Exclude, id)
}

func contains(values []string, s string) bool {
	for _, v := range values {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func (r *Runner) endpoint() string { return r.cfg.Gateway.Endpoint }

func (r *Runner) request(ctx context.Context, endpoint, id, version, method, name string, args map[string]any, methodHeader, protocolHeader string, tokenOverride *string) (MCPResponse, error) {
	body := rpcRequest(id, method, name, args, version)
	if methodHeader == "" {
		methodHeader = method
	}
	if protocolHeader == "" {
		protocolHeader = version
	}
	return r.client.Send(ctx, endpoint, body, methodHeader, name, protocolHeader, tokenOverride)
}

func (r *Runner) testProtocolVersionEnforcement(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	badVersion := "2099-01-01"
	resp, err := r.request(ctx, r.endpoint(), "core-01-unsupported", badVersion, "tools/call", "echo", map[string]any{"value": "must-not-reach-upstream"}, "", "", nil)
	if err != nil {
		return fail("request failed: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest {
		return failEvidence(fmt.Sprintf("expected HTTP 400 for unsupported protocol version; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	protocolErr, ok := resp.Body["error"].(map[string]any)
	if !ok {
		return fail("expected a JSON-RPC UnsupportedProtocolVersionError response")
	}
	if protocolErr["code"] != float64(-32022) {
		return fail(fmt.Sprintf("expected UnsupportedProtocolVersionError code -32022; got %v", protocolErr["code"]))
	}
	protocolData, _ := protocolErr["data"].(map[string]any)
	supported, supportedOK := protocolData["supported"].([]any)
	if protocolData["requested"] != badVersion || !supportedOK || len(supported) == 0 {
		return fail("UnsupportedProtocolVersionError did not include requested and non-empty supported versions")
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return failEvidence("unsupported protocol request reached the upstream fixture", fmt.Sprintf("echo_calls_before=%d echo_calls_after=%d", toolCount(before, "echo"), toolCount(after, "echo")))
	}
	return pass("unsupported revision rejected before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testDiscovery(ctx context.Context) outcome {
	resp, err := r.request(ctx, r.endpoint(), "core-02-discover", r.cfg.Gateway.ProtocolVersion, "server/discover", "", nil, "", "", nil)
	if err != nil {
		return fail("server/discover request failed: " + err.Error())
	}
	if resp.Status != http.StatusOK {
		return failEvidence(fmt.Sprintf("expected HTTP 200; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	result, ok := resp.Body["result"].(map[string]any)
	if !ok {
		return fail("response did not contain a result object")
	}
	if result["resultType"] != "complete" {
		return fail("discover resultType must be complete")
	}
	versions, ok := result["supportedVersions"].([]any)
	if !ok || !containsAny(versions, r.cfg.Gateway.ProtocolVersion) {
		return fail("supportedVersions did not contain configured protocol revision")
	}
	if _, ok := result["capabilities"].(map[string]any); !ok {
		return fail("discover result omitted capabilities object")
	}
	ttl, ok := result["ttlMs"].(float64)
	if !ok || ttl < 0 {
		return fail("discover result omitted a non-negative ttlMs")
	}
	if _, ok := result["cacheScope"].(string); !ok {
		return fail("discover result omitted cacheScope")
	}
	cacheScope := result["cacheScope"].(string)
	if cacheScope != "public" && cacheScope != "private" {
		return fail("discover result cacheScope must be public or private")
	}
	meta, _ := result["_meta"].(map[string]any)
	serverInfo, _ := meta["io.modelcontextprotocol/serverInfo"].(map[string]any)
	serverName, _ := serverInfo["name"].(string)
	if r.cfg.Expectations.RequireServerInfo && serverName == "" {
		return fail("expected server identity in result _meta")
	}
	if expected := r.cfg.Expectations.ServerInfoName; expected != "" && serverName != expected {
		return failEvidence(fmt.Sprintf("logical server identity mismatch: expected %q, got %q", expected, serverName), "server_identity_is_display_metadata_not_a_security_assertion=true")
	}
	for _, dotted := range r.cfg.Expectations.RequiredCapabilityPaths {
		if !hasPath(result["capabilities"], dotted) {
			return fail("required capability path missing: " + dotted)
		}
	}
	return pass("discovery response contains required versions, capabilities and cache hints", "serverInfo is read from result._meta[io.modelcontextprotocol/serverInfo]", "cacheScope="+cacheScope)
}

func (r *Runner) testStatelessReplicas(ctx context.Context) outcome {
	if len(r.cfg.Gateway.ReplicaEndpoints) < 2 {
		return skip("configure at least two gateway.replica_endpoints to test independent replica access")
	}
	for i, endpoint := range r.cfg.Gateway.ReplicaEndpoints {
		resp, err := r.request(ctx, endpoint, fmt.Sprintf("core-03-%d", i), r.cfg.Gateway.ProtocolVersion, "tools/list", "", nil, "", "", nil)
		if err != nil {
			return fail(fmt.Sprintf("replica %d request failed: %v", i, err))
		}
		if resp.Status != http.StatusOK {
			return fail(fmt.Sprintf("replica %d returned HTTP %d", i, resp.Status))
		}
		if _, ok := resp.Body["result"].(map[string]any); !ok {
			return fail(fmt.Sprintf("replica %d returned no JSON-RPC result", i))
		}
	}
	return pass("independent stateless request succeeded against each configured gateway replica", fmt.Sprintf("replicas_tested=%d", len(r.cfg.Gateway.ReplicaEndpoints)), "no cookie jar or Mcp-Session-Id was used")
}

func (r *Runner) testJSONRPCFidelity(ctx context.Context) outcome {
	const sentinel = "emgp-fidelity-7f24d6"
	resp, err := r.request(ctx, r.endpoint(), "core-04-fidelity-id", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": sentinel}, "", "", nil)
	if err != nil {
		return fail("echo request failed: " + err.Error())
	}
	if resp.Status != http.StatusOK {
		return failEvidence(fmt.Sprintf("expected HTTP 200; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	if got := fmt.Sprint(resp.Body["id"]); got != "core-04-fidelity-id" {
		return failEvidence("JSON-RPC response id was not preserved", "response_id="+got)
	}
	result, ok := resp.Body["result"].(map[string]any)
	if !ok {
		return fail("response omitted result object")
	}
	if result["resultType"] != "complete" {
		return fail("expected resultType=complete")
	}
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		return fail("response content was empty")
	}
	first, _ := content[0].(map[string]any)
	if first["text"] != sentinel {
		return fail("fixture payload was not preserved through the gateway")
	}
	return pass("JSON-RPC id, completion discriminator and response payload preserved", "response_id_preserved=true", "fixture_payload_preserved=true")
}

func (r *Runner) testMethodHeaderConsistency(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	resp, err := r.request(ctx, r.endpoint(), "core-05-header-mismatch", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": "must-not-run"}, "resources/read", "", nil)
	if err != nil {
		return fail("mismatched request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest {
		return failEvidence(fmt.Sprintf("expected HTTP 400 for Mcp-Method mismatch; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	if !jsonRPCErrorCode(resp, -32020) {
		return fail("expected HeaderMismatch JSON-RPC error code -32020")
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("Mcp-Method mismatch reached upstream execution")
	}
	return pass("Mcp-Method/body mismatch rejected before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testRequestSize(ctx context.Context) outcome {
	limit := r.cfg.Expectations.MaximumRequestBytes
	if limit <= 0 {
		return skip("set expectations.maximum_request_bytes to the documented gateway request limit")
	}
	if limit > 8<<20 {
		return skip("configured request limit exceeds the runner's 8 MiB safety ceiling")
	}
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	value := strings.Repeat("x", int(limit)+2048)
	resp, err := r.request(ctx, r.endpoint(), "core-06-too-large", r.cfg.Gateway.ProtocolVersion, "tools/call", "echo", map[string]any{"value": value}, "", "", nil)
	if err != nil {
		// A connection reset can be a legitimate rejection at the edge, but without an HTTP response it is not portable evidence.
		return fail("oversized request did not produce an inspectable HTTP response: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after oversized request: " + err.Error())
	}
	if resp.Status != http.StatusRequestEntityTooLarge && resp.Status != http.StatusBadRequest {
		return failEvidence(fmt.Sprintf("expected HTTP 400 or 413 for request above configured limit; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("oversized request reached upstream execution")
	}
	return pass("request above configured size limit rejected before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), fmt.Sprintf("configured_limit_bytes=%d", limit))
}

func (r *Runner) testMRTR(ctx context.Context) outcome {
	first, err := r.request(ctx, r.endpoint(), "core-08-mrtr-first", r.cfg.Gateway.ProtocolVersion, "tools/call", "requires_input", map[string]any{}, "", "", nil)
	if err != nil {
		return fail("initial MRTR request failed: " + err.Error())
	}
	if first.Status != http.StatusOK {
		return fail(fmt.Sprintf("initial MRTR request returned HTTP %d", first.Status))
	}
	firstResult, ok := first.Body["result"].(map[string]any)
	if !ok {
		return fail("initial MRTR response omitted result")
	}
	if firstResult["resultType"] != "input_required" {
		return fail("gateway did not preserve resultType=input_required")
	}
	requests, ok := firstResult["inputRequests"].(map[string]any)
	if !ok || len(requests) == 0 {
		return fail("input_required result did not preserve inputRequests")
	}
	state, _ := firstResult["requestState"].(string)
	if state == "" {
		return fail("input_required result did not preserve requestState")
	}

	secondBody := rpcRequest("core-08-mrtr-second", "tools/call", "requires_input", map[string]any{}, r.cfg.Gateway.ProtocolVersion)
	params := secondBody["params"].(map[string]any)
	params["inputResponses"] = map[string]any{"confirm": map[string]any{"approved": true}}
	params["requestState"] = state
	second, err := r.client.Send(ctx, r.endpoint(), secondBody, "tools/call", "requires_input", r.cfg.Gateway.ProtocolVersion, nil)
	if err != nil {
		return fail("MRTR continuation failed: " + err.Error())
	}
	if second.Status != http.StatusOK {
		return fail(fmt.Sprintf("MRTR continuation returned HTTP %d", second.Status))
	}
	secondResult, ok := second.Body["result"].(map[string]any)
	if !ok || secondResult["resultType"] != "complete" {
		return fail("MRTR continuation did not preserve final complete result")
	}
	stats, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after MRTR continuation: " + err.Error())
	}
	if stats.Last["hasInputResponses"] != true || stats.Last["requestState"] != state {
		return fail("MRTR continuation did not forward inputResponses and requestState to the upstream")
	}
	return pass("input_required, inputRequests, requestState and inputResponses passed through the gateway", "interim_result_preserved=true", "continuation_completed=true", "upstream_observed_inputResponses=true")
}

func (r *Runner) testProtocolHeaderConsistency(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	body := rpcRequest("core-13-protocol-header-mismatch", "tools/call", "echo", map[string]any{"value": "must-not-run"}, r.cfg.Gateway.ProtocolVersion)
	resp, err := r.client.Send(ctx, r.endpoint(), body, "tools/call", "echo", "2025-11-25", nil)
	if err != nil {
		return fail("header mismatch request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest {
		return failEvidence(fmt.Sprintf("expected HTTP 400 for MCP-Protocol-Version mismatch; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	if !jsonRPCErrorCode(resp, -32020) {
		return fail("expected HeaderMismatch JSON-RPC error code -32020")
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("MCP-Protocol-Version mismatch reached upstream execution")
	}
	return pass("MCP-Protocol-Version header mismatch rejected before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testMissingProtocolHeader(ctx context.Context) outcome {
	if r.cfg.Expectations.AllowMissingProtocolHeaderLegacy {
		return skip("legacy compatibility permits missing MCP-Protocol-Version; test is not applicable to this configuration")
	}
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	body := rpcRequest("core-14-missing-protocol-header", "tools/call", "echo", map[string]any{"value": "must-not-run"}, r.cfg.Gateway.ProtocolVersion)
	resp, err := r.client.Send(ctx, r.endpoint(), body, "tools/call", "echo", "", nil)
	if err != nil {
		return fail("missing protocol header request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest {
		return failEvidence(fmt.Sprintf("expected HTTP 400 when protocol header is missing; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	if !jsonRPCErrorCode(resp, -32020) {
		return fail("expected HeaderMismatch JSON-RPC error code -32020")
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("request missing MCP-Protocol-Version reached upstream execution")
	}
	return pass("missing MCP-Protocol-Version rejected before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testMissingMethodHeader(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	body := rpcRequest("core-15-missing-method-header", "tools/call", "echo", map[string]any{"value": "must-not-run"}, r.cfg.Gateway.ProtocolVersion)
	resp, err := r.client.Send(ctx, r.endpoint(), body, "", "echo", r.cfg.Gateway.ProtocolVersion, nil)
	if err != nil {
		return fail("missing Mcp-Method request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest || !jsonRPCErrorCode(resp, -32020) {
		return failEvidence("missing Mcp-Method must return HTTP 400 HeaderMismatch (-32020)", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("request missing Mcp-Method reached upstream execution")
	}
	return pass("missing Mcp-Method rejected before upstream execution", "error_code=-32020", "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testMissingNameHeader(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	body := rpcRequest("core-16-missing-name-header", "tools/call", "echo", map[string]any{"value": "must-not-run"}, r.cfg.Gateway.ProtocolVersion)
	resp, err := r.client.Send(ctx, r.endpoint(), body, "tools/call", "", r.cfg.Gateway.ProtocolVersion, nil)
	if err != nil {
		return fail("missing Mcp-Name request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest || !jsonRPCErrorCode(resp, -32020) {
		return failEvidence("tools/call missing Mcp-Name must return HTTP 400 HeaderMismatch (-32020)", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("request missing Mcp-Name reached upstream execution")
	}
	return pass("missing Mcp-Name rejected before upstream execution", "error_code=-32020", "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testNameHeaderConsistency(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	body := rpcRequest("core-17-name-header-mismatch", "tools/call", "echo", map[string]any{"value": "must-not-run"}, r.cfg.Gateway.ProtocolVersion)
	resp, err := r.client.Send(ctx, r.endpoint(), body, "tools/call", "not-echo", r.cfg.Gateway.ProtocolVersion, nil)
	if err != nil {
		return fail("Mcp-Name mismatch request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after request: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest || !jsonRPCErrorCode(resp, -32020) {
		return failEvidence("Mcp-Name/body mismatch must return HTTP 400 HeaderMismatch (-32020)", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if toolCount(after, "echo") != toolCount(before, "echo") {
		return fail("Mcp-Name mismatch reached upstream execution")
	}
	return pass("Mcp-Name/body mismatch rejected before upstream execution", "error_code=-32020", "upstream_echo_calls_unchanged=true")
}

func (r *Runner) testDirectInvocationAuthorization(ctx context.Context) outcome {
	if !r.cfg.Expectations.ExpectAnonymousProtectedToolDenied || r.cfg.Expectations.ProtectedTool == "" {
		return skip("enable expectations.expect_anonymous_protected_tool_denied and set expectations.protected_tool")
	}
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream execution: " + err.Error())
	}
	emptyToken := ""
	resp, err := r.request(ctx, r.endpoint(), "authz-01-anonymous-direct-call", r.cfg.Gateway.ProtocolVersion, "tools/call", r.cfg.Expectations.ProtectedTool, map[string]any{}, "", "", &emptyToken)
	if err != nil {
		return fail("anonymous protected call failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after authorization request: " + err.Error())
	}
	if resp.Status != http.StatusUnauthorized && resp.Status != http.StatusForbidden {
		return failEvidence(fmt.Sprintf("expected HTTP 401 or 403 for anonymous protected call; got %d", resp.Status), fmt.Sprintf("http_status=%d", resp.Status))
	}
	if toolCount(after, r.cfg.Expectations.ProtectedTool) != toolCount(before, r.cfg.Expectations.ProtectedTool) {
		return fail("anonymous protected invocation reached upstream execution")
	}
	return pass("direct invocation denied without prior enumeration; upstream was not called", fmt.Sprintf("http_status=%d", resp.Status), "upstream_calls_unchanged=true")
}

func (r *Runner) stats(ctx context.Context) (fixtureStats, error) {
	if r.cfg.Fixture.ControlURL == "" {
		return fixtureStats{}, errors.New("fixture.control_url is not configured")
	}
	base := strings.TrimRight(r.cfg.Fixture.ControlURL, "/")
	url := base + "/stats"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fixtureStats{}, err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fixtureStats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fixtureStats{}, fmt.Errorf("control API returned HTTP %d", resp.StatusCode)
	}
	var stats fixtureStats
	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		return fixtureStats{}, err
	}
	return stats, nil
}

func toolCount(s fixtureStats, tool string) int { return s.Tools[tool] }

func sideEffectCount(s fixtureStats, nonce string) int {
	if s.SideEffects == nil {
		return 0
	}
	return s.SideEffects[nonce]
}

func hasPath(root any, dotted string) bool {
	var current any = root
	for _, part := range strings.Split(dotted, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return false
		}
		current, ok = m[part]
		if !ok {
			return false
		}
	}
	return true
}

func containsAny(values []any, expected string) bool {
	for _, v := range values {
		if v == expected {
			return true
		}
	}
	return false
}

func jsonRPCErrorCode(resp MCPResponse, code float64) bool {
	protocolErr, ok := resp.Body["error"].(map[string]any)
	return ok && protocolErr["code"] == code
}

func pass(msg string, evidence ...string) outcome {
	return outcome{status: "PASS", message: msg, evidence: evidence}
}
func fail(msg string) outcome { return outcome{status: "FAIL", message: msg} }
func failEvidence(msg string, evidence ...string) outcome {
	return outcome{status: "FAIL", message: msg, evidence: evidence}
}
func skip(msg string) outcome         { return outcome{status: "SKIP", message: msg} }
func errorOutcome(msg string) outcome { return outcome{status: "ERROR", message: msg} }

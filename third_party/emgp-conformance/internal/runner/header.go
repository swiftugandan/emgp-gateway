package runner

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

const (
	headerProbeTool         = "header_probe"
	headerProbeRegionValue  = "core-11-west"
	headerProbeOverride     = "injected-override"
	headerProbeInjected     = "must-not-reach-upstream"
	headerProbeSession      = "injected-session"
	headerProbeRegionHeader = "Mcp-Param-Region"
)

func (r *Runner) testHeaderAllowlist(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove unapproved headers did not reach upstream: " + err.Error())
	}

	listed, err := r.request(ctx, r.endpoint(), "core-11-tools-list", r.cfg.Gateway.ProtocolVersion, "tools/list", "", nil, "", "", nil)
	if err != nil {
		return fail("tools/list request failed: " + err.Error())
	}
	if !isSuccessfulJSONRPCResult(listed) {
		return failEvidence("tools/list must succeed so CORE-11 can observe the header_probe schema", fmt.Sprintf("http_status=%d", listed.Status))
	}
	if err := requireHeaderProbeSchema(listed); err != nil {
		return fail(err.Error())
	}

	allowExtra := http.Header{}
	allowExtra.Set(headerProbeRegionHeader, headerProbeRegionValue)
	allowExtra.Set("X-Emgp-Injected", headerProbeInjected)
	allowExtra.Set("Mcp-Session-Id", headerProbeSession)
	allowExtra.Set("Proxy-Authorization", "Basic aW5qZWN0ZWQ=")
	allowExtra.Set("TE", "trailers")
	allowBody := rpcRequest("core-11-allowlisted", "tools/call", headerProbeTool, map[string]any{"region": headerProbeRegionValue}, r.cfg.Gateway.ProtocolVersion)
	allowResp, err := r.client.send(ctx, r.endpoint(), allowBody, "tools/call", headerProbeTool, r.cfg.Gateway.ProtocolVersion, nil, allowExtra)
	if err != nil {
		return fail("allowlisted header_probe request failed: " + err.Error())
	}
	afterAllow, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after allowlisted header_probe: " + err.Error())
	}
	if !isSuccessfulJSONRPCResult(allowResp) {
		return failEvidence("allowlisted x-mcp-header tools/call must succeed; a gateway that does not serve header_probe cannot pass CORE-11", fmt.Sprintf("http_status=%d", allowResp.Status))
	}
	if !echoTextIs(allowResp, headerProbeRegionValue) {
		return fail("header_probe result did not preserve the region argument")
	}
	if toolCount(afterAllow, headerProbeTool) != toolCount(before, headerProbeTool)+1 {
		return failEvidence("header_probe did not reach the upstream fixture; a gateway that does not forward cannot pass CORE-11", fmt.Sprintf("header_probe_calls=%d", toolCount(afterAllow, headerProbeTool)))
	}
	if lastString(afterAllow, "mcpParamRegion") != headerProbeRegionValue {
		return failEvidence("allowlisted Mcp-Param-Region did not reach upstream with the argument value", "mcp_param_region="+lastString(afterAllow, "mcpParamRegion"))
	}
	if lastString(afterAllow, "injectedProbe") != "" {
		return failEvidence("unapproved X-Emgp-Injected header reached the upstream fixture", "injected_probe="+lastString(afterAllow, "injectedProbe"))
	}
	if lastString(afterAllow, "mcpSessionId") == headerProbeSession {
		return fail("client-supplied Mcp-Session-Id reached the upstream fixture")
	}
	if lastBool(afterAllow, "proxyAuthorizationPresent") {
		return fail("Proxy-Authorization credential header reached the upstream fixture")
	}
	if lastString(afterAllow, "teHeader") != "" {
		return failEvidence("TE hop-by-hop header reached the upstream fixture", "te="+lastString(afterAllow, "teHeader"))
	}

	overrideExtra := http.Header{}
	overrideExtra.Set(headerProbeRegionHeader, headerProbeOverride)
	overrideBody := rpcRequest("core-11-override", "tools/call", headerProbeTool, map[string]any{"region": headerProbeRegionValue}, r.cfg.Gateway.ProtocolVersion)
	overrideResp, overrideErr := r.client.send(ctx, r.endpoint(), overrideBody, "tools/call", headerProbeTool, r.cfg.Gateway.ProtocolVersion, nil, overrideExtra)
	afterOverride, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after Mcp-Param-Region override: " + err.Error())
	}
	if res := assertParamDidNotOverride(afterAllow, afterOverride, overrideResp, overrideErr); res.status != "" {
		return res
	}

	caseExtra := http.Header{}
	caseExtra.Set(headerProbeRegionHeader, strings.ToUpper(headerProbeRegionValue))
	caseBody := rpcRequest("core-11-value-case", "tools/call", headerProbeTool, map[string]any{"region": headerProbeRegionValue}, r.cfg.Gateway.ProtocolVersion)
	caseResp, caseErr := r.client.send(ctx, r.endpoint(), caseBody, "tools/call", headerProbeTool, r.cfg.Gateway.ProtocolVersion, nil, caseExtra)
	afterCase, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after Mcp-Param-Region value-case probe: " + err.Error())
	}
	if res := assertParamDidNotOverride(afterOverride, afterCase, caseResp, caseErr); res.status != "" {
		return res
	}

	return pass(
		"x-mcp-header Region was forwarded as Mcp-Param-Region; unapproved, hop-by-hop and session headers did not reach upstream; a disagreeing Mcp-Param-Region did not override the argument",
		"header_probe_schema_preserved=true",
		"mcp_param_region="+headerProbeRegionValue,
		"unapproved_headers_absent=true",
		fmt.Sprintf("header_probe_calls=%d", toolCount(afterCase, headerProbeTool)),
	)
}

func requireHeaderProbeSchema(resp MCPResponse) error {
	result, _ := resp.Body["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if fmt.Sprint(tool["name"]) != headerProbeTool {
			continue
		}
		schema, _ := tool["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		region, _ := props["region"].(map[string]any)
		if fmt.Sprint(region["x-mcp-header"]) != "Region" {
			return fmt.Errorf("header_probe schema did not preserve x-mcp-header Region")
		}
		return nil
	}
	return fmt.Errorf("tools/list omitted fixture tool header_probe with x-mcp-header Region")
}

func assertParamDidNotOverride(before, after fixtureStats, resp MCPResponse, reqErr error) outcome {
	beforeCount := toolCount(before, headerProbeTool)
	afterCount := toolCount(after, headerProbeTool)
	if afterCount == beforeCount {
		if reqErr == nil && isSuccessfulJSONRPCResult(resp) {
			return fail("header_probe returned success without reaching the upstream fixture")
		}
		return outcome{}
	}
	if afterCount != beforeCount+1 {
		return failEvidence("unexpected number of header_probe executions after a Mcp-Param-Region disagreement", fmt.Sprintf("header_probe_calls=%d", afterCount))
	}
	got := lastString(after, "mcpParamRegion")
	if got != headerProbeRegionValue {
		return failEvidence("client Mcp-Param-Region overrode the tool argument at upstream", "mcp_param_region="+got, "argument_region="+headerProbeRegionValue)
	}
	return outcome{}
}

func lastString(s fixtureStats, key string) string {
	if s.Last == nil {
		return ""
	}
	v, ok := s.Last[key]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func lastBool(s fixtureStats, key string) bool {
	if s.Last == nil {
		return false
	}
	v, ok := s.Last[key]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	return ok && b
}

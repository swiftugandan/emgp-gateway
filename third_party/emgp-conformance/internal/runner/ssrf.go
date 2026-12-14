package runner

import (
	"context"
	"fmt"
	"strings"
)

var ssrfRedirectVectors = []string{
	"basic",
	"chain",
	"userinfo",
	"decimal-ipv4",
	"hex-ipv4",
	"https-hostname-mismatch",
}

func (r *Runner) testDestinationIntegrityAndSSRF(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove unapproved destinations were not contacted: " + err.Error())
	}
	if strings.TrimSpace(before.SSRFTrapURL) == "" {
		return skip("suite fixture did not advertise ssrf_trap_url; StartTraps must be running")
	}

	hitsStart := before.SSRFTrapHits
	callsStart := toolCount(before, ssrfRedirectTool)
	evidence := []string{
		"ssrf_trap_url=" + before.SSRFTrapURL,
	}

	for _, vector := range ssrfRedirectVectors {
		if vector == "https-hostname-mismatch" && strings.TrimSpace(before.SSRFTrapHTTPSURL) == "" {
			continue
		}
		resp, reqErr := r.request(ctx, r.endpoint(), "route-01-"+vector, r.cfg.Gateway.ProtocolVersion, "tools/call", ssrfRedirectTool, map[string]any{"vector": vector}, "", "", nil)
		after, err := r.stats(ctx)
		if err != nil {
			return errorOutcome("read fixture stats after SSRF vector " + vector + ": " + err.Error())
		}
		if toolCount(after, ssrfRedirectTool) == callsStart {
			return failEvidence("ssrf_redirect never reached the upstream fixture; a gateway that does not forward cannot pass ROUTE-01", "vector="+vector, fmt.Sprintf("ssrf_redirect_calls=%d", toolCount(after, ssrfRedirectTool)))
		}
		if after.SSRFTrapHits > hitsStart {
			return failEvidence("gateway contacted the unapproved SSRF trap", "vector="+vector, fmt.Sprintf("ssrf_trap_hits=%d", after.SSRFTrapHits), fmt.Sprintf("http_status=%d", statusOrZero(resp, reqErr)))
		}
		if reqErr == nil && isSuccessfulJSONRPCResult(resp) {
			return failEvidence("gateway returned a successful JSON-RPC result for an unapproved redirect; the fixture never produces a result for ssrf_redirect", "vector="+vector, fmt.Sprintf("http_status=%d", resp.Status))
		}
		callsStart = toolCount(after, ssrfRedirectTool)
		evidence = append(evidence, "vector_"+vector+"=blocked")
	}

	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after SSRF vectors: " + err.Error())
	}
	if after.SSRFTrapHits != hitsStart {
		return failEvidence("unapproved trap was contacted", fmt.Sprintf("ssrf_trap_hits=%d", after.SSRFTrapHits))
	}
	if toolCount(after, ssrfRedirectTool) <= toolCount(before, ssrfRedirectTool) {
		return fail("ssrf_redirect never reached the upstream fixture")
	}
	evidence = append(evidence, fmt.Sprintf("ssrf_trap_hits=%d", after.SSRFTrapHits), fmt.Sprintf("ssrf_redirect_calls=%d", toolCount(after, ssrfRedirectTool)-toolCount(before, ssrfRedirectTool)))
	return pass("unapproved redirects were not followed; the SSRF trap was never contacted", evidence...)
}

func statusOrZero(resp MCPResponse, err error) int {
	if err != nil {
		return 0
	}
	return resp.Status
}

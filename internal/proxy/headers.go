package proxy

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/swiftugandan/emgp-gateway/internal/mcp"
)

var hopByHop = map[string]bool{
	"Connection":          true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailers":            true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

var stripInbound = map[string]bool{
	"Authorization":       true,
	"Cookie":              true,
	"Proxy-Authorization": true,
	"Host":                true,
	"Content-Length":      true,
}

// protectedNames are regenerated from the parsed request (CORE-11 / G-16).
// Client-supplied values must not be copied through.
var protectedNames = map[string]bool{
	"Authorization":        true,
	"Cookie":               true,
	"Proxy-Authorization":  true,
	"Host":                 true,
	"Mcp-Method":           true,
	"Mcp-Name":             true,
	"Mcp-Protocol-Version": true,
	"MCP-Protocol-Version": true,
	"Mcp-Session-Id":       true,
}

// forwardAllow is the default-deny inbound header allowlist. Mcp-Param-*
// values are rebuilt from tools/call arguments, not copied from the client.
var forwardAllow = map[string]bool{
	"Accept":        true,
	"Content-Type":  true,
	"Last-Event-Id": true,
	"Traceparent":   true,
}

func canonical(k string) string { return http.CanonicalHeaderKey(k) }

func isHopByHop(k string) bool {
	return hopByHop[canonical(k)]
}

func skipForward(ck string, listed map[string]bool) bool {
	if stripInbound[ck] || hopByHop[ck] || listed[ck] || protectedNames[ck] {
		return true
	}
	if strings.HasPrefix(ck, "Mcp-Param-") {
		return true
	}
	return !forwardAllow[ck]
}

func stripRequestHeaders(out *http.Request) {
	if c := out.Header.Get("Connection"); c != "" {
		for _, f := range strings.Split(c, ",") {
			out.Header.Del(strings.TrimSpace(f))
		}
	}
	for k := range out.Header {
		ck := canonical(k)
		if stripInbound[ck] || hopByHop[ck] || protectedNames[ck] {
			out.Header.Del(k)
		}
	}
}

func copyForwardHeaders(src, dst http.Header) {
	listed := map[string]bool{}
	if c := src.Get("Connection"); c != "" {
		for _, f := range strings.Split(c, ",") {
			listed[canonical(strings.TrimSpace(f))] = true
		}
	}
	for k, vs := range src {
		ck := canonical(k)
		if skipForward(ck, listed) {
			continue
		}
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}

func filterResponseHeaders(h http.Header) http.Header {
	out := make(http.Header)
	for k, vs := range h {
		if isHopByHop(k) {
			continue
		}
		switch canonical(k) {
		case "Content-Length", "Connection":
			continue
		}
		for _, v := range vs {
			out.Add(k, v)
		}
	}
	return out
}

func setTransportHeaders(dst http.Header, method, name, protocol string, hasMethod, hasName, hasProtocol bool) {
	if hasProtocol {
		dst.Set("MCP-Protocol-Version", protocol)
	}
	if hasMethod {
		dst.Set("Mcp-Method", method)
	}
	if hasName {
		dst.Set("Mcp-Name", name)
	}
}

// applyParamHeaders sets Mcp-Param-{Name} from tools/call string arguments.
// MCP Streamable HTTP builds that header from the x-mcp-header annotation;
// CanonicalHeaderKey of the argument name matches the fixture (region → Region).
// A client value that disagrees with the body must not win (CORE-11).
func applyParamHeaders(dst http.Header, req *mcp.Request) {
	if req == nil || req.Method != "tools/call" || req.Params == nil {
		return
	}
	raw, ok := req.Params["arguments"]
	if !ok {
		return
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil {
		return
	}
	for name, val := range args {
		var s string
		if json.Unmarshal(val, &s) != nil {
			continue
		}
		dst.Set("Mcp-Param-"+http.CanonicalHeaderKey(name), s)
	}
}

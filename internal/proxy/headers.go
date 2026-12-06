package proxy

import (
	"net/http"
	"strings"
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

var protectedNames = map[string]bool{
	"Authorization":        true,
	"Cookie":               true,
	"Proxy-Authorization":  true,
	"Host":                 true,
	"Mcp-Method":           true,
	"Mcp-Name":             true,
	"Mcp-Protocol-Version": true,
	"MCP-Protocol-Version": true,
}

func canonical(k string) string { return http.CanonicalHeaderKey(k) }

func isHopByHop(k string) bool {
	return hopByHop[canonical(k)]
}

func stripRequestHeaders(out *http.Request) {
	if c := out.Header.Get("Connection"); c != "" {
		for _, f := range strings.Split(c, ",") {
			out.Header.Del(strings.TrimSpace(f))
		}
	}
	for k := range out.Header {
		ck := canonical(k)
		if stripInbound[ck] || hopByHop[ck] {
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
		if stripInbound[ck] || hopByHop[ck] || listed[ck] {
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

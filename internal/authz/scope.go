package authz

import (
	"context"
	"net/url"
	"strings"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type scopeAuthorizer struct {
	mode string
	byID map[string]*config.Route
}

// NewScopeAuthorizer enforces route default_scopes plus per-operation overrides.
func NewScopeAuthorizer(cfg config.Config) Authorizer {
	byID := make(map[string]*config.Route, len(cfg.Servers))
	for i := range cfg.Servers {
		rt := cfg.Servers[i]
		if rt.ID == "" {
			continue
		}
		cp := rt
		byID[rt.ID] = &cp
	}
	return scopeAuthorizer{mode: cfg.Auth.Mode, byID: byID}
}

func (a scopeAuthorizer) Authorize(ctx context.Context, p *identity.Principal, op Operation, route *config.Route) error {
	if strings.EqualFold(a.mode, "none") {
		return nil
	}
	rt := route
	if rt == nil && op.RouteID != "" {
		rt = a.byID[op.RouteID]
	}
	meta := resourceMetadataURL(rt)
	if p == nil {
		return gwerr.MissingToken(meta)
	}
	if rt == nil {
		return gwerr.InsufficientScope(nil, meta)
	}
	pol, err := livePolicy(ctx, rt)
	if err != nil {
		return gwerr.PolicyUnavailable(err)
	}
	required := requiredScopes(pol, op)
	if !p.HasScopes(required...) {
		return gwerr.InsufficientScope(required, meta)
	}
	return nil
}

// livePolicy returns the policy used for this decision. When Policy.File is
// set, the file is re-read every time; a stale in-memory copy is never used.
func livePolicy(ctx context.Context, rt *config.Route) (config.Policy, error) {
	if rt.Policy.File == "" {
		return rt.Policy, nil
	}
	if err := ctx.Err(); err != nil {
		return config.Policy{}, err
	}
	return LoadPolicyFile(rt.Policy.File)
}

func requiredScopes(pol config.Policy, op Operation) []string {
	required := copyScopes(pol.DefaultScopes)
	if pol.Methods != nil {
		if o, ok := pol.Methods[op.Method]; ok {
			required = copyScopes(o.Scopes)
		}
	}
	switch op.Method {
	case "tools/call":
		if pol.Tools != nil {
			if o, ok := pol.Tools[op.Name]; ok {
				required = copyScopes(o.Scopes)
			}
		}
	case "prompts/get":
		if pol.Prompts != nil {
			if o, ok := pol.Prompts[op.Name]; ok {
				required = copyScopes(o.Scopes)
			}
		}
	case "resources/read":
		if prefix, ok := longestPrefix(pol.Resources, op.Name); ok {
			required = copyScopes(pol.Resources[prefix].Scopes)
		}
	}
	return required
}

func copyScopes(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func longestPrefix(m map[string]config.OpPolicy, uri string) (string, bool) {
	if m == nil || uri == "" {
		return "", false
	}
	best := ""
	found := false
	for prefix := range m {
		if !uriPrefixMatch(uri, prefix) {
			continue
		}
		if !found || len(prefix) > len(best) {
			best = prefix
			found = true
		}
	}
	return best, found
}

// uriPrefixMatch is a URI-path prefix: exact match, or prefix plus '/', '?', or '#'.
// "file://vault" does not match "file://vault-evil".
func uriPrefixMatch(uri, prefix string) bool {
	if prefix == "" || !strings.HasPrefix(uri, prefix) {
		return false
	}
	if len(uri) == len(prefix) {
		return true
	}
	if strings.HasSuffix(prefix, "/") {
		return true
	}
	switch uri[len(prefix)] {
	case '/', '?', '#':
		return true
	default:
		return false
	}
}

func resourceMetadataURL(route *config.Route) string {
	if route == nil || route.Resource == "" {
		return ""
	}
	u, err := url.Parse(route.Resource)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	path := u.EscapedPath()
	u.RawQuery = ""
	u.Fragment = ""
	u.RawPath = ""
	u.Path = "/.well-known/oauth-protected-resource" + path
	return u.String()
}

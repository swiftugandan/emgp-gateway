package config

import "strings"

func validateAuth(errs *FieldErrors, a Auth) {
	switch a.Mode {
	case "jwt", "none":
	default:
		*errs = append(*errs, FieldError{Path: "auth.mode", Message: "must be jwt or none", Hint: "Use \"jwt\" for the conformance harness."})
	}
	if a.Mode == "none" {
		return
	}
	if len(a.AuthorizationServers) == 0 {
		*errs = append(*errs, FieldError{Path: "auth.authorization_servers", Message: "must contain at least one issuer", Hint: "Add issuer and jwks_uri for the trusted authorization server."})
	}
	for i, as := range a.AuthorizationServers {
		prefix := pathf("auth.authorization_servers[%d]", i)
		validateAbsURL(errs, prefix+".issuer", as.Issuer, true)
		validateAbsURL(errs, prefix+".jwks_uri", as.JWKSURI, false)
	}
	for i, alg := range a.AcceptedAlgs {
		u := strings.ToUpper(alg)
		if u != "RS256" && u != "ES256" {
			*errs = append(*errs, FieldError{Path: pathf("auth.accepted_algs[%d]", i), Message: "alg " + alg + " is not allowed", Hint: "Allow only RS256 and ES256."})
		}
	}
	if a.ClockSkew < 0 {
		*errs = append(*errs, FieldError{Path: "auth.clock_skew", Message: "must not be negative", Hint: "Use \"60s\"."})
	}
	if a.JWKSMinRefresh < 0 {
		*errs = append(*errs, FieldError{Path: "auth.jwks_min_refresh", Message: "must not be negative", Hint: "Use \"30s\"."})
	}
}

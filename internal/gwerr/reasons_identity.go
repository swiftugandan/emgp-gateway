package gwerr

import (
	"net/http"
	"strings"
)

const (
	ReasonMissingToken      Reason = "missing_token"
	ReasonInvalidToken      Reason = "invalid_token"
	ReasonInsufficientScope Reason = "insufficient_scope"
	ReasonPolicyUnavailable Reason = "policy_unavailable"
)

func quoteParam(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// MissingToken is 401 / -32001 when no bearer token is present.
func MissingToken(metadataURL string) *Error {
	ch := "Bearer"
	if metadataURL != "" {
		ch += " resource_metadata=" + quoteParam(metadataURL)
	}
	return &Error{
		HTTPStatus:      http.StatusUnauthorized,
		RPCCode:         RPCUnauthorized,
		Reason:          ReasonMissingToken,
		Message:         "access token is required",
		Hint:            "Send Authorization: Bearer with an at+jwt from a trusted authorization server.",
		WWWAuthenticate: ch,
	}
}

// InvalidToken is 401 / -32001 when a bearer token fails validation.
func InvalidToken(description, metadataURL string) *Error {
	if description == "" {
		description = "token is invalid"
	}
	parts := []string{`error="invalid_token"`, "error_description=" + quoteParam(description)}
	if metadataURL != "" {
		parts = append(parts, "resource_metadata="+quoteParam(metadataURL))
	}
	return &Error{
		HTTPStatus:      http.StatusUnauthorized,
		RPCCode:         RPCUnauthorized,
		Reason:          ReasonInvalidToken,
		Message:         "access token is invalid",
		Hint:            "Obtain a new at+jwt from the trusted authorization server for this resource.",
		WWWAuthenticate: "Bearer " + strings.Join(parts, ", "),
	}
}

// InsufficientScope is 403 / -32003 when the principal lacks a required scope.
func InsufficientScope(required []string, metadataURL string) *Error {
	if required == nil {
		required = []string{}
	}
	scope := strings.Join(required, " ")
	parts := []string{`error="insufficient_scope"`}
	if scope != "" {
		parts = append(parts, "scope="+quoteParam(scope))
	}
	if metadataURL != "" {
		parts = append(parts, "resource_metadata="+quoteParam(metadataURL))
	}
	return &Error{
		HTTPStatus:      http.StatusForbidden,
		RPCCode:         RPCForbidden,
		Reason:          ReasonInsufficientScope,
		Message:         "access token is missing a required scope",
		Hint:            "Request a token that includes the scopes listed in required_scopes.",
		Data:            map[string]any{"required_scopes": required},
		WWWAuthenticate: "Bearer " + strings.Join(parts, ", "),
	}
}

// PolicyUnavailable is 503 / -32603 when the live policy source cannot be
// loaded or evaluated. The request is denied before upstream.
func PolicyUnavailable(err error) *Error {
	return &Error{
		HTTPStatus: http.StatusServiceUnavailable,
		RPCCode:    RPCInternal,
		Reason:     ReasonPolicyUnavailable,
		Message:    "authorization policy is unavailable",
		Hint:       "The policy source could not be loaded or evaluated. Restore servers[].policy.file, then retry.",
		Retryable:  true,
		Cause:      err,
	}
}

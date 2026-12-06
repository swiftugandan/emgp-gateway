package gwerr

import (
	"errors"
	"fmt"
)

// DocsBase is the URL prefix for per-reason documentation.
const DocsBase = "https://github.com/swiftugandan/emgp-gateway/blob/main/docs/errors.md#"

// Reason is a stable snake_case identifier documented in docs/errors.md.
type Reason string

// Error is the machine-readable gateway error written by mcp.WriteError.
// Cause is logged at debug and is never serialised to the client.
type Error struct {
	HTTPStatus      int
	RPCCode         int
	Reason          Reason
	Message         string
	Hint            string
	Retryable       bool
	Data            map[string]any
	WWWAuthenticate string
	Cause           error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return fmt.Sprintf("%s: %s", e.Reason, e.Message)
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// DocsURL returns the documentation URL for this error's reason.
func (e *Error) DocsURL() string {
	if e == nil || e.Reason == "" {
		return DocsBase + "internal_error"
	}
	return DocsBase + string(e.Reason)
}

// As extracts a *Error from err, wrapping unknown errors as Internal.
func As(err error) (*Error, bool) {
	if err == nil {
		return nil, false
	}
	var ge *Error
	if errors.As(err, &ge) {
		return ge, true
	}
	return nil, false
}

// Internal wraps any non-gwerr error as 500 / -32603 reason internal_error.
func Internal(err error) *Error {
	if err == nil {
		return &Error{
			HTTPStatus: 500,
			RPCCode:    RPCInternal,
			Reason:     ReasonInternalError,
			Message:    "internal error",
			Hint:       "Retry the request. If it persists, report the request id.",
			Retryable:  true,
		}
	}
	if ge, ok := As(err); ok {
		return ge
	}
	return &Error{
		HTTPStatus: 500,
		RPCCode:    RPCInternal,
		Reason:     ReasonInternalError,
		Message:    "internal error",
		Hint:       "Retry the request. If it persists, report the request id.",
		Retryable:  true,
		Cause:      err,
	}
}

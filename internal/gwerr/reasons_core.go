package gwerr

const (
	ReasonRequestTooLarge           Reason = "request_too_large"
	ReasonParseError                Reason = "parse_error"
	ReasonInvalidRequest            Reason = "invalid_request"
	ReasonInternalError             Reason = "internal_error"
	ReasonUpstreamUnavailable       Reason = "upstream_unavailable"
	ReasonUpstreamTimeout           Reason = "upstream_timeout"
	ReasonUpstreamResponseTooLarge  Reason = "upstream_response_too_large"
)

// RequestTooLarge is 413 / -32600 when the body exceeds limits.max_request_bytes.
func RequestTooLarge() *Error {
	return &Error{
		HTTPStatus: 413,
		RPCCode:    RPCInvalidRequest,
		Reason:     ReasonRequestTooLarge,
		Message:    "request body exceeds the configured size limit",
		Hint:       "Reduce the request size or raise limits.max_request_bytes.",
		Retryable:  false,
	}
}

// ParseError is 400 / -32700 for invalid JSON.
func ParseError(err error) *Error {
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCParseError,
		Reason:     ReasonParseError,
		Message:    "request body is not valid JSON",
		Hint:       "Send a single JSON-RPC 2.0 object.",
		Retryable:  false,
		Cause:      err,
	}
}

// InvalidRequest is 400 / -32600 for a well-formed JSON value that is not a valid JSON-RPC request.
func InvalidRequest(message, hint string) *Error {
	if message == "" {
		message = "invalid JSON-RPC request"
	}
	if hint == "" {
		hint = "Send a single JSON-RPC 2.0 object with method and params as an object."
	}
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCInvalidRequest,
		Reason:     ReasonInvalidRequest,
		Message:    message,
		Hint:       hint,
		Retryable:  false,
	}
}

// UpstreamUnavailable is 502 / -32603 when the upstream cannot be reached.
func UpstreamUnavailable(err error) *Error {
	return &Error{
		HTTPStatus: 502,
		RPCCode:    RPCInternal,
		Reason:     ReasonUpstreamUnavailable,
		Message:    "upstream MCP server is unavailable",
		Hint:       "Check servers[].upstream.url and retry.",
		Retryable:  true,
		Cause:      err,
	}
}

// UpstreamTimeout is 504 / -32603 when the upstream exceeds limits.upstream_timeout.
func UpstreamTimeout(err error) *Error {
	return &Error{
		HTTPStatus: 504,
		RPCCode:    RPCInternal,
		Reason:     ReasonUpstreamTimeout,
		Message:    "upstream MCP server timed out",
		Hint:       "Retry later, or raise limits.upstream_timeout for slow methods.",
		Retryable:  true,
		Cause:      err,
	}
}

// UpstreamResponseTooLarge is 502 / -32603 when the buffered upstream body exceeds the cap.
func UpstreamResponseTooLarge() *Error {
	return &Error{
		HTTPStatus: 502,
		RPCCode:    RPCInternal,
		Reason:     ReasonUpstreamResponseTooLarge,
		Message:    "upstream response exceeds the configured size limit",
		Hint:       "Raise limits.max_response_bytes or avoid buffering this method.",
		Retryable:  false,
	}
}

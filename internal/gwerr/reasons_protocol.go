package gwerr

const (
	ReasonHeaderMissing              Reason = "header_missing"
	ReasonHeaderMismatch             Reason = "header_mismatch"
	ReasonUnsupportedProtocolVersion Reason = "unsupported_protocol_version"
	ReasonBatchNotSupported          Reason = "batch_not_supported"
	maxHeaderValueBytes                     = 256
)

const (
	HeaderProtocolVersion = "MCP-Protocol-Version"
	HeaderMethod          = "Mcp-Method"
	HeaderName            = "Mcp-Name"
)

func clipHeaderValue(s string) string {
	if len(s) <= maxHeaderValueBytes {
		return s
	}
	return s[:maxHeaderValueBytes]
}

func headerData(header, expected, received string) map[string]any {
	return map[string]any{
		"header":   header,
		"expected": clipHeaderValue(expected),
		"received": clipHeaderValue(received),
	}
}

func headerHint(header string) string {
	switch header {
	case HeaderMethod:
		return "Set Mcp-Method to the JSON-RPC method."
	case HeaderProtocolVersion:
		return "Set MCP-Protocol-Version to the protocol date in params._meta."
	case HeaderName:
		return "Set Mcp-Name to the exact value required for this method."
	default:
		return "Set " + header + " to the expected value."
	}
}

// HeaderMissing is 400 / -32020 when a required MCP transport header is absent.
func HeaderMissing(header, expected string) *Error {
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCHeaderMismatch,
		Reason:     ReasonHeaderMissing,
		Message:    header + " header is required",
		Hint:       headerHint(header),
		Retryable:  false,
		Data:       headerData(header, expected, ""),
	}
}

// HeaderMismatch is 400 / -32020 when a transport header disagrees with the body.
func HeaderMismatch(header, expected, received string) *Error {
	msg := header + " header does not match the request"
	hint := headerHint(header)
	if header == HeaderName {
		msg = "Mcp-Name header does not match params.name"
		hint = "Set Mcp-Name to the exact tool name in params.name."
	}
	if header == HeaderMethod {
		msg = "Mcp-Method header does not match the JSON-RPC method"
	}
	if header == HeaderProtocolVersion {
		msg = "MCP-Protocol-Version header does not match params._meta protocolVersion"
	}
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCHeaderMismatch,
		Reason:     ReasonHeaderMismatch,
		Message:    msg,
		Hint:       hint,
		Retryable:  false,
		Data:       headerData(header, expected, received),
	}
}

// HeaderNameMismatch is HeaderMismatch for Mcp-Name against a named params member.
func HeaderNameMismatch(param, expected, received string) *Error {
	e := HeaderMismatch(HeaderName, expected, received)
	e.Message = "Mcp-Name header does not match params." + param
	e.Hint = "Set Mcp-Name to the exact " + param + " in params." + param + "."
	return e
}

// UnsupportedProtocolVersion is 400 / -32022 when the protocol revision is not supported.
func UnsupportedProtocolVersion(requested string, supported []string) *Error {
	copySupported := append([]string(nil), supported...)
	expected := ""
	if len(copySupported) > 0 {
		expected = copySupported[0]
	}
	data := headerData(HeaderProtocolVersion, expected, requested)
	data["requested"] = clipHeaderValue(requested)
	data["supported"] = copySupported
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCUnsupportedProtocolVersion,
		Reason:     ReasonUnsupportedProtocolVersion,
		Message:    "protocol version is not supported",
		Hint:       "Use a protocol date listed in data.supported.",
		Retryable:  false,
		Data:       data,
	}
}

// BatchNotSupported is 400 / -32600 for a JSON-RPC batch. ParseRequest rejects
// batches before PhaseTransport; this constructor is the protocol reason.
func BatchNotSupported() *Error {
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCInvalidRequest,
		Reason:     ReasonBatchNotSupported,
		Message:    "JSON-RPC batches are not supported",
		Hint:       "Send a single JSON-RPC 2.0 object, not an array.",
		Retryable:  false,
		Data:       headerData("", "", ""),
	}
}

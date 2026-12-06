package gwerr

const (
	ReasonAuditUnavailable Reason = "audit_unavailable"
)

// AuditUnavailable is 503 / -32603 when the audit sink fails closed.
// The caller must use this instead of the original result.
func AuditUnavailable() *Error {
	return &Error{
		HTTPStatus: 503,
		RPCCode:    RPCInternal,
		Reason:     ReasonAuditUnavailable,
		Message:    "audit sink is unavailable",
		Hint:       "The audit sink failed closed. Check audit.sink and audit.path, then retry.",
		Retryable:  true,
	}
}

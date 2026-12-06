package gwerr

const (
	ReasonTaskNotOwned      Reason = "task_not_owned"
	ReasonCursorNotOwned    Reason = "cursor_not_owned"
	ReasonInvalidCursor     Reason = "invalid_cursor"
	ReasonUnsafeResourceURI Reason = "unsafe_resource_uri"
)

// TaskNotOwned is 403 / -32003 when tasks/get|update|cancel names a task
// this principal does not own, or a task the gateway has no record of.
// Both cases use this constructor so there is no existence oracle.
func TaskNotOwned() *Error {
	return &Error{
		HTTPStatus: 403,
		RPCCode:    RPCForbidden,
		Reason:     ReasonTaskNotOwned,
		Message:    "task is not owned by this principal",
		Hint:       "Use a taskId created by this principal.",
		Retryable:  false,
	}
}

// CursorNotOwned is 403 / -32003 when events/poll presents a cursor bound
// to a different principal.
func CursorNotOwned() *Error {
	return &Error{
		HTTPStatus: 403,
		RPCCode:    RPCForbidden,
		Reason:     ReasonCursorNotOwned,
		Message:    "event cursor is not owned by this principal",
		Hint:       "Poll with a cursor issued to this principal, or pass a null cursor to bootstrap.",
		Retryable:  false,
	}
}

// InvalidCursor is 400 / -32602 when events/poll presents a malformed,
// forged or expired cursor.
func InvalidCursor() *Error {
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCInvalidParams,
		Reason:     ReasonInvalidCursor,
		Message:    "event cursor is malformed, forged or expired",
		Hint:       "Pass a cursor from a previous events/poll for this principal, or null to bootstrap.",
		Retryable:  false,
	}
}

// UnsafeResourceURI is 400 / -32602 when resources/read or skills/get
// names a URI with unsafe path elements. Nothing is forwarded.
func UnsafeResourceURI() *Error {
	return &Error{
		HTTPStatus: 400,
		RPCCode:    RPCInvalidParams,
		Reason:     ReasonUnsafeResourceURI,
		Message:    "resource URI contains unsafe path elements",
		Hint:       "Use a skill or resource URI without dot segments, encoded slashes or control characters, at most 2048 bytes.",
		Retryable:  false,
	}
}

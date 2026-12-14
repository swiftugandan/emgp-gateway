package introspection

import "errors"

// Kind classifies an introspection failure without putting token material in the message.
type Kind int

const (
	KindConfig Kind = iota + 1
	KindURL
	KindRedirect
	KindFetch
	KindTooLarge
	KindMalformed
	KindDuplicate
)

// Error is an RFC 7662 processing failure. Messages never include the token.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Msg
}

// AsError extracts an *Error from err.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

func fail(k Kind, msg string) *Error {
	return &Error{Kind: k, Msg: msg}
}

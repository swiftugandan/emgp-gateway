package jwt

import "errors"

// Kind classifies a JWT failure without putting token material in the message.
type Kind int

const (
	KindMalformed Kind = iota + 1
	KindOversized
	KindDuplicate
	KindAlg
	KindTyp
	KindCrit
	KindSignature
	KindIssuer
	KindAudience
	KindExpired
	KindNotYetValid
	KindIssuedAt
	KindSubject
	KindUnverified
)

// Error is a JWT processing failure. Messages never include the token.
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

func malformed(msg string) *Error {
	return fail(KindMalformed, msg)
}

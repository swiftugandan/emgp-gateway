package jwks

import "errors"

type Kind int

const (
	KindMalformed Kind = iota + 1
	KindDuplicate
	KindTooLarge
	KindRedirect
	KindUnknownKey
	KindUnknownIssuer
	KindFetch
	KindURL
)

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

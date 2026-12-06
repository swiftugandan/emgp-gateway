package config

import (
	"fmt"
	"strings"
)

// FieldError is one validation problem, with a JSON path and a hint.
type FieldError struct {
	Path    string
	Message string
	Hint    string
}

func (e FieldError) Error() string {
	if e.Hint == "" {
		return fmt.Sprintf("%s: %s", e.Path, e.Message)
	}
	return fmt.Sprintf("%s: %s; hint: %s", e.Path, e.Message, e.Hint)
}

// FieldErrors is every validation problem found in one Validate pass.
type FieldErrors []FieldError

func (e FieldErrors) Error() string {
	if len(e) == 0 {
		return ""
	}
	parts := make([]string, len(e))
	for i, fe := range e {
		parts[i] = fe.Error()
	}
	return strings.Join(parts, "\n")
}

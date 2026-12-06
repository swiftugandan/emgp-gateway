package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

type tpCtxKey struct{}

type w3cTracer struct{}

type w3cSpan struct{}

// ValidTraceparent reports whether s is a W3C traceparent:
// 00-{32 lowercase hex}-{16 lowercase hex}-{2 hex flags}, with non-zero ids.
func ValidTraceparent(s string) bool {
	parts := strings.Split(s, "-")
	if len(parts) != 4 {
		return false
	}
	if parts[0] != "00" || !isHex(parts[1], 32) || !isHex(parts[2], 16) || !isHex(parts[3], 2) {
		return false
	}
	if allZeroHex(parts[1]) || allZeroHex(parts[2]) {
		return false
	}
	return true
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		default:
			return false
		}
	}
	return true
}

func allZeroHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

// WithTraceparent stores a traceparent on ctx. Invalid values are stored;
// w3cTracer.Start replaces them.
func WithTraceparent(ctx context.Context, traceparent string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, tpCtxKey{}, traceparent)
}

// TraceparentFromContext returns the traceparent stored by WithTraceparent or Start.
func TraceparentFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	s, ok := ctx.Value(tpCtxKey{}).(string)
	if !ok || s == "" {
		return "", false
	}
	return s, true
}

// InjectHTTP sets the traceparent header from ctx when it is valid.
// A valid context value replaces any header already copied from the client.
func InjectHTTP(ctx context.Context, h http.Header) {
	if h == nil {
		return
	}
	tp, ok := TraceparentFromContext(ctx)
	if !ok || !ValidTraceparent(tp) {
		return
	}
	h.Set("traceparent", tp)
}

func (w3cTracer) Start(ctx context.Context, _ string) (context.Context, Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	tp, _ := TraceparentFromContext(ctx)
	if !ValidTraceparent(tp) {
		ctx = WithTraceparent(ctx, newTraceparent())
	}
	return ctx, w3cSpan{}
}

func (w3cSpan) SetAttr(string, any) {}
func (w3cSpan) End(error)           {}

func newTraceparent() string {
	var tid [16]byte
	var sid [8]byte
	fillNonZero(tid[:])
	fillNonZero(sid[:])
	return "00-" + hex.EncodeToString(tid[:]) + "-" + hex.EncodeToString(sid[:]) + "-01"
}

func fillNonZero(b []byte) {
	if len(b) == 0 {
		return
	}
	if _, err := rand.Read(b); err == nil && !allZero(b) {
		return
	}
	b[0] = 1
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

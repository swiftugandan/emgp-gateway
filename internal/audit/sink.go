package audit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"sync"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

const (
	maxNameLen  = 256
	maxRPCIDLen = 128
)

// jwtLike matches a compact JWS (header.payload.signature) so a token cannot
// be written into JSONL. Event has no fields for headers, bodies, arguments
// or cursors; scrub is a second barrier for string fields.
var jwtLike = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}(?:\.[A-Za-z0-9_-]{8,}){2}`)

// bearerLike matches an Authorization-style bearer token left in a string field.
var bearerLike = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/-]+=*`)

// multi tees each accepted event to a primary sink and the in-memory ring.
// It implements Sink and Reader.
type multi struct {
	ring          *ring
	mu            sync.Mutex
	primary       Sink
	kind          string
	failOpen      bool
	redactSubject bool
}

// New builds the process audit sink from cfg.
//
// Every event is sanitized, then appended to an in-memory ring of
// DefaultRingCapacity records and written to the primary sink. The ring
// keeps events the gateway attempted to write, including a primary failure.
// Sink "file" appends JSONL to cfg.Path (the file is created, writes are
// serialized, and Close closes it). Any other sink value, including
// "stdout" and the empty default, writes JSONL through NewStdoutSink: w
// when it is non-nil, otherwise os.Stdout.
//
// RedactSubject clears Subject before the write. Name is truncated to 256
// bytes and RPCID to 128. JWT-shaped strings and bearer tokens are stripped
// from every string field. Tokens, headers, bodies, arguments and cursors
// are not fields of Event and are never serialized.
//
// on_failure "fail_open" logs a primary write error with slog and returns
// nil. Any other value, including "fail_closed", returns that error.
//
// The returned Sink also implements Reader.
func New(cfg config.Audit, w io.Writer) (Sink, error) {
	var primary Sink
	kind := "stdout"
	if cfg.Sink == "file" {
		if cfg.Path == "" {
			return nil, errors.New("audit: path is required when sink is file")
		}
		fs, err := newFileSink(cfg.Path)
		if err != nil {
			return nil, err
		}
		primary = fs
		kind = "file"
	} else {
		primary = NewStdoutSink(w)
	}
	return &multi{
		ring:          newRing(DefaultRingCapacity),
		primary:       primary,
		kind:          kind,
		failOpen:      cfg.OnFailure == "fail_open",
		redactSubject: cfg.RedactSubject,
	}, nil
}

func (s *multi) Write(ctx context.Context, e Event) error {
	e = sanitize(e, s.redactSubject)
	s.mu.Lock()
	s.ring.add(e)
	var err error
	if s.primary == nil {
		err = errors.New("audit: sink closed")
	} else {
		err = s.primary.Write(ctx, e)
	}
	kind := s.kind
	failOpen := s.failOpen
	s.mu.Unlock()
	if err == nil || !failOpen {
		return err
	}
	slog.Error("audit write failed", "err", err, "sink", kind)
	return nil
}

func (s *multi) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.primary == nil {
		return nil
	}
	err := s.primary.Close()
	s.primary = nil
	return err
}

func (s *multi) Recent(limit int, f Filter) []Event {
	return s.ring.Recent(limit, f)
}

func sanitize(e Event, redactSubject bool) Event {
	if redactSubject {
		e.Subject = ""
	}
	e.RequestID = scrub(e.RequestID)
	e.RPCID = clip(scrub(e.RPCID), maxRPCIDLen)
	e.TraceID = scrub(e.TraceID)
	e.Route = scrub(e.Route)
	e.Method = scrub(e.Method)
	e.Name = clip(scrub(e.Name), maxNameLen)
	e.PrincipalKey = scrub(e.PrincipalKey)
	e.Subject = scrub(e.Subject)
	e.ClientID = scrub(e.ClientID)
	e.PrincipalType = scrub(e.PrincipalType)
	e.Reason = scrub(e.Reason)
	e.Stage = scrub(e.Stage)
	e.ProtocolVersion = scrub(e.ProtocolVersion)
	e.GatewayVersion = scrub(e.GatewayVersion)
	e.ConfigDigest = scrub(e.ConfigDigest)
	return e
}

func scrub(s string) string {
	if s == "" {
		return ""
	}
	s = jwtLike.ReplaceAllString(s, "")
	s = bearerLike.ReplaceAllString(s, "")
	return s
}

func clip(s string, n int) string {
	if n < 0 || len(s) <= n {
		return s
	}
	return s[:n]
}

var (
	_ Sink   = (*multi)(nil)
	_ Reader = (*multi)(nil)
)

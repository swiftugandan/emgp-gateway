package events

import (
	"errors"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type Binding struct {
	RouteID       string
	PrincipalKey  string
	EventName     string
}

var (
	ErrCursorForeign   = errors.New("cursor bound to another principal")
	ErrCursorMalformed = errors.New("cursor malformed or forged")
	ErrCursorExpired   = errors.New("cursor expired")
)

type Sealer interface {
	Seal(b Binding, upstreamCursor string) (string, error)
	Open(b Binding, sealed string) (string, error)
}

type KeyRing struct {
	ActiveKID string
	Keys      map[string][]byte
}

type nopSealer struct{}

func (nopSealer) Seal(_ Binding, upstreamCursor string) (string, error) {
	return upstreamCursor, nil
}

func (nopSealer) Open(_ Binding, sealed string) (string, error) {
	return sealed, nil
}

func ParseKeyRing(spec string) (*KeyRing, error) {
	_ = spec
	return &KeyRing{Keys: map[string][]byte{}}, nil
}

func NewHMACSealer(ring *KeyRing, ttl time.Duration, now func() time.Time) Sealer {
	_ = ring
	_ = ttl
	_ = now
	return nopSealer{}
}

func NewOpenStage(s Sealer) pipeline.Stage {
	_ = s
	return pipeline.NopStage{N: "events.open", P: pipeline.PhaseExtensions}
}

func NewSealHook(s Sealer) pipeline.ResponseHook {
	_ = s
	return pipeline.NopHook{N: "events.seal"}
}

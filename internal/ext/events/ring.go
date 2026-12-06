package events

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

const cursorKeyBytes = 32
const defaultCursorKeysEnv = "EMGP_CURSOR_KEYS"

var (
	ErrCursorForeign   = errors.New("cursor bound to another principal")
	ErrCursorMalformed = errors.New("cursor malformed or forged")
	ErrCursorExpired   = errors.New("cursor expired")
)

type Binding struct {
	RouteID      string
	PrincipalKey string
	EventName    string
}

type Sealer interface {
	Seal(b Binding, upstreamCursor string) (string, error)
	Open(b Binding, sealed string) (string, error)
}

type KeyRing struct {
	ActiveKID string
	Keys      map[string][]byte
}

// ParseKeyRing parses "kid:base64(32 bytes),kid2:…". The first key is
// active. An empty spec reads EMGP_CURSOR_KEYS. If that is also empty,
// a process-local ephemeral key is generated so F0's ParseKeyRing("")
// call site still starts.
func ParseKeyRing(spec string) (*KeyRing, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		spec = strings.TrimSpace(os.Getenv(defaultCursorKeysEnv))
	}
	if spec == "" {
		return ephemeralRing()
	}
	ring := &KeyRing{Keys: make(map[string][]byte)}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kid, rest, ok := strings.Cut(part, ":")
		if !ok || !validKID(kid) || rest == "" {
			return nil, fmt.Errorf("cursor key ring entry is invalid")
		}
		key, err := decodeKey(rest)
		if err != nil {
			return nil, err
		}
		if _, dup := ring.Keys[kid]; dup {
			return nil, fmt.Errorf("cursor key ring has a duplicate kid")
		}
		ring.Keys[kid] = key
		if ring.ActiveKID == "" {
			ring.ActiveKID = kid
		}
	}
	if ring.ActiveKID == "" {
		return nil, fmt.Errorf("cursor key ring is empty")
	}
	return ring, nil
}

func ephemeralRing() (*KeyRing, error) {
	var key [cursorKeyBytes]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, err
	}
	return &KeyRing{
		ActiveKID: "ephemeral",
		Keys:      map[string][]byte{"ephemeral": key[:]},
	}, nil
}

func validKID(kid string) bool {
	if kid == "" {
		return false
	}
	for i := 0; i < len(kid); i++ {
		c := kid[i]
		if c == '_' || c == '-' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	encodings := []func(string) ([]byte, error){
		base64.StdEncoding.DecodeString,
		base64.RawStdEncoding.DecodeString,
		base64.URLEncoding.DecodeString,
		base64.RawURLEncoding.DecodeString,
	}
	for _, dec := range encodings {
		b, err := dec(s)
		if err == nil && len(b) == cursorKeyBytes {
			return b, nil
		}
	}
	return nil, fmt.Errorf("cursor key must decode to 32 bytes")
}

package events

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

const cursorVersion = "ec1"

type cursorPayload struct {
	R string `json:"r"`
	P string `json:"p"`
	E string `json:"e"`
	C string `json:"c"`
	X int64  `json:"x"`
}

type hmacSealer struct {
	ring *KeyRing
	ttl  time.Duration
	now  func() time.Time
}

func NewHMACSealer(ring *KeyRing, ttl time.Duration, now func() time.Time) Sealer {
	if now == nil {
		now = time.Now
	}
	return &hmacSealer{ring: ring, ttl: ttl, now: now}
}

func (s *hmacSealer) Seal(b Binding, upstreamCursor string) (string, error) {
	if s == nil || s.ring == nil || s.ring.ActiveKID == "" {
		return "", ErrCursorMalformed
	}
	key, ok := s.ring.Keys[s.ring.ActiveKID]
	if !ok || len(key) != cursorKeyBytes {
		return "", ErrCursorMalformed
	}
	now := s.now()
	exp := now.Add(s.ttl).Unix()
	if s.ttl <= 0 {
		exp = now.Add(24 * time.Hour).Unix()
	}
	raw, err := json.Marshal(cursorPayload{
		R: b.RouteID,
		P: b.PrincipalKey,
		E: b.EventName,
		C: upstreamCursor,
		X: exp,
	})
	if err != nil {
		return "", ErrCursorMalformed
	}
	mac := hmacSHA256(key, raw)
	return cursorVersion + "." + s.ring.ActiveKID + "." +
		base64.RawURLEncoding.EncodeToString(raw) + "." +
		base64.RawURLEncoding.EncodeToString(mac), nil
}

func (s *hmacSealer) Open(b Binding, sealed string) (string, error) {
	if s == nil || s.ring == nil || len(s.ring.Keys) == 0 {
		return "", ErrCursorMalformed
	}
	parts := strings.Split(sealed, ".")
	if len(parts) != 4 || parts[0] != cursorVersion || parts[1] == "" || parts[2] == "" || parts[3] == "" {
		return "", ErrCursorMalformed
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", ErrCursorMalformed
	}
	wantMAC, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return "", ErrCursorMalformed
	}
	if !s.verifyMAC(parts[1], payload, wantMAC) {
		return "", ErrCursorMalformed
	}
	var p cursorPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return "", ErrCursorMalformed
	}
	now := s.now().Unix()
	if p.X > 0 && now >= p.X {
		return "", ErrCursorExpired
	}
	if p.P != b.PrincipalKey {
		return "", ErrCursorForeign
	}
	if p.R != b.RouteID || p.E != b.EventName {
		return "", ErrCursorMalformed
	}
	return p.C, nil
}

func (s *hmacSealer) verifyMAC(kid string, payload, want []byte) bool {
	if key, ok := s.ring.Keys[kid]; ok && hmacEqual(key, payload, want) {
		return true
	}
	for id, key := range s.ring.Keys {
		if id == kid {
			continue
		}
		if hmacEqual(key, payload, want) {
			return true
		}
	}
	return false
}

func hmacSHA256(key, payload []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func hmacEqual(key, payload, want []byte) bool {
	if len(key) != cursorKeyBytes {
		return false
	}
	got := hmacSHA256(key, payload)
	return subtle.ConstantTimeCompare(got, want) == 1
}

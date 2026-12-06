package events

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

func FuzzOpenCursor(f *testing.F) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 7)
	}
	k := base64.StdEncoding.EncodeToString(raw)
	ring, err := ParseKeyRing("k1:" + k)
	if err != nil {
		f.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	s := NewHMACSealer(ring, time.Hour, func() time.Time { return now })
	b := Binding{RouteID: "fixture", PrincipalKey: "alice", EventName: "demo.activity"}
	good, err := s.Seal(b, "cursor:v1:0")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Add("cursor:v1:0")
	f.Add("")
	f.Add("ec1.k1.aaa.bbb")
	f.Add("ec1..x.y")
	f.Fuzz(func(t *testing.T, sealed string) {
		_, err := s.Open(b, sealed)
		if err == nil {
			return
		}
		if !errors.Is(err, ErrCursorForeign) && !errors.Is(err, ErrCursorMalformed) && !errors.Is(err, ErrCursorExpired) {
			t.Fatalf("unexpected error %v", err)
		}
	})
}

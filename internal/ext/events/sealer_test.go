package events

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func mustKey(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func mustKey2(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(32 - i)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func TestParseKeyRingAndRoundTrip(t *testing.T) {
	t.Setenv("EMGP_CURSOR_KEYS", "")
	k1 := mustKey(t)
	ring, err := ParseKeyRing("k1:" + k1)
	if err != nil || ring.ActiveKID != "k1" {
		t.Fatal(err, ring)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s := NewHMACSealer(ring, time.Hour, func() time.Time { return now })
	b := Binding{RouteID: "fixture", PrincipalKey: "alice", EventName: "demo.activity"}
	sealed, err := s.Seal(b, "cursor:v1:0")
	if err != nil || !strings.HasPrefix(sealed, "ec1.k1.") {
		t.Fatal(sealed, err)
	}
	got, err := s.Open(b, sealed)
	if err != nil || got != "cursor:v1:0" {
		t.Fatal(got, err)
	}
}

func TestOpenRejectsForeignExpiredForged(t *testing.T) {
	k1 := mustKey(t)
	ring, err := ParseKeyRing("k1:" + k1)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	clock := now
	s := NewHMACSealer(ring, time.Hour, func() time.Time { return clock })
	alice := Binding{RouteID: "fixture", PrincipalKey: "alice", EventName: "demo.activity"}
	sealed, err := s.Seal(alice, "cursor:v1:0")
	if err != nil {
		t.Fatal(err)
	}
	bob := alice
	bob.PrincipalKey = "bob"
	if _, err := s.Open(bob, sealed); !errors.Is(err, ErrCursorForeign) {
		t.Fatalf("foreign: %v", err)
	}
	wrongEvent := alice
	wrongEvent.EventName = "other"
	if _, err := s.Open(wrongEvent, sealed); !errors.Is(err, ErrCursorMalformed) {
		t.Fatalf("event: %v", err)
	}
	wrongRoute := alice
	wrongRoute.RouteID = "other"
	if _, err := s.Open(wrongRoute, sealed); !errors.Is(err, ErrCursorMalformed) {
		t.Fatalf("route: %v", err)
	}
	if _, err := s.Open(alice, "cursor:v1:0"); !errors.Is(err, ErrCursorMalformed) {
		t.Fatalf("plaintext: %v", err)
	}
	if _, err := s.Open(alice, sealed+"x"); !errors.Is(err, ErrCursorMalformed) {
		t.Fatalf("tamper: %v", err)
	}
	clock = now.Add(2 * time.Hour)
	if _, err := s.Open(alice, sealed); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("expired: %v", err)
	}
}

func TestKeyRotation(t *testing.T) {
	oldK := mustKey(t)
	newK := mustKey2(t)
	oldRing, err := ParseKeyRing("old:" + oldK + ",new:" + newK)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	oldS := NewHMACSealer(oldRing, time.Hour, func() time.Time { return now })
	b := Binding{RouteID: "r", PrincipalKey: "p", EventName: "e"}
	sealedOld, err := oldS.Seal(b, "up-1")
	if err != nil || !strings.Contains(sealedOld, ".old.") {
		t.Fatal(sealedOld, err)
	}
	newRing, err := ParseKeyRing("new:" + newK + ",old:" + oldK)
	if err != nil {
		t.Fatal(err)
	}
	newS := NewHMACSealer(newRing, time.Hour, func() time.Time { return now })
	got, err := newS.Open(b, sealedOld)
	if err != nil || got != "up-1" {
		t.Fatalf("old key should still verify: %s %v", got, err)
	}
	sealedNew, err := newS.Seal(b, "up-2")
	if err != nil || !strings.Contains(sealedNew, ".new.") {
		t.Fatal(sealedNew, err)
	}
	got, err = newS.Open(b, sealedNew)
	if err != nil || got != "up-2" {
		t.Fatal(got, err)
	}
}

func TestParseKeyRingErrors(t *testing.T) {
	t.Setenv("EMGP_CURSOR_KEYS", "")
	if _, err := ParseKeyRing("bad"); err == nil {
		t.Fatal("expected error")
	}
	if _, err := ParseKeyRing("k1:AAAA"); err == nil {
		t.Fatal("short key")
	}
	k := mustKey(t)
	if _, err := ParseKeyRing("k1:" + k + ",k1:" + k); err == nil {
		t.Fatal("duplicate")
	}
	ring, err := ParseKeyRing("")
	if err != nil || ring.ActiveKID == "" {
		t.Fatal(err, ring)
	}
}

func TestParseKeyRingFromEnv(t *testing.T) {
	k := mustKey(t)
	t.Setenv("EMGP_CURSOR_KEYS", "envk:"+k)
	ring, err := ParseKeyRing("")
	if err != nil || ring.ActiveKID != "envk" {
		t.Fatal(err, ring)
	}
}

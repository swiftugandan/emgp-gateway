package events

import (
	"testing"
	"time"
)

func TestSealerStub(t *testing.T) {
	ring, err := ParseKeyRing("k1:AAAA")
	if err != nil || ring == nil {
		t.Fatal(err)
	}
	s := NewHMACSealer(ring, time.Hour, time.Now)
	out, err := s.Seal(Binding{}, "cur")
	if err != nil || out != "cur" {
		t.Fatal(out, err)
	}
	got, err := s.Open(Binding{}, "cur")
	if err != nil || got != "cur" {
		t.Fatal(got, err)
	}
	if NewOpenStage(s).Name() == "" || NewSealHook(s).Applies(nil) {
		t.Fatal("stage/hook")
	}
}

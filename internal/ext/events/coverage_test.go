package events

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

func TestSealerNilAndTTLZero(t *testing.T) {
	s := NewHMACSealer(nil, 0, nil)
	if _, err := s.Seal(Binding{}, "c"); !errors.Is(err, ErrCursorMalformed) {
		t.Fatal(err)
	}
	if _, err := s.Open(Binding{}, "ec1.k.a.b"); !errors.Is(err, ErrCursorMalformed) {
		t.Fatal(err)
	}
	raw := make([]byte, 32)
	k := base64.RawURLEncoding.EncodeToString(raw)
	ring, err := ParseKeyRing("kid-1:" + k)
	if err != nil {
		t.Fatal(err)
	}
	s = NewHMACSealer(ring, 0, nil)
	sealed, err := s.Seal(Binding{RouteID: "r"}, "up")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Open(Binding{RouteID: "r"}, sealed)
	if err != nil || got != "up" {
		t.Fatal(got, err)
	}
}

func TestOpenBadEncodingAndUnknownKIDStillVerifies(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = 9
	}
	k := base64.StdEncoding.EncodeToString(raw)
	ring, err := ParseKeyRing("k1:" + k)
	if err != nil {
		t.Fatal(err)
	}
	s := NewHMACSealer(ring, time.Hour, time.Now)
	sealed, err := s.Seal(Binding{EventName: "e"}, "u")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(sealed, ".")
	parts[1] = "unknown"
	if _, err := s.Open(Binding{EventName: "e"}, strings.Join(parts, ".")); err != nil {
		t.Fatalf("mac should verify with any ring key: %v", err)
	}
	if _, err := s.Open(Binding{}, "ec1.k1.@@.@@"); !errors.Is(err, ErrCursorMalformed) {
		t.Fatal(err)
	}
	if _, err := s.Open(Binding{}, "ec1.k1."+base64.RawURLEncoding.EncodeToString([]byte("notjson"))+"."+parts[3]); !errors.Is(err, ErrCursorMalformed) {
		t.Fatal(err)
	}
	short := &hmacSealer{ring: &KeyRing{ActiveKID: "k", Keys: map[string][]byte{"k": []byte("short")}}, now: time.Now, ttl: time.Hour}
	if _, err := short.Seal(Binding{}, "c"); !errors.Is(err, ErrCursorMalformed) {
		t.Fatal(err)
	}
}

func TestOpenStageCursorVariants(t *testing.T) {
	raw := make([]byte, 32)
	k := base64.StdEncoding.EncodeToString(raw)
	ring, _ := ParseKeyRing("k1:" + k)
	s := NewHMACSealer(ring, time.Hour, time.Now)
	st := NewOpenStage(s)
	if err := st.Handle(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	req, _ := mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"e","cursor":""}}`))
	if err := st.Handle(context.Background(), &pipeline.Exchange{Req: req}); err == nil {
		t.Fatal("empty cursor")
	}
	req, _ = mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"e","cursor":1}}`))
	if err := st.Handle(context.Background(), &pipeline.Exchange{Req: req}); err == nil {
		t.Fatal("numeric cursor")
	}
	req, _ = mcp.ParseRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if err := st.Handle(context.Background(), &pipeline.Exchange{Req: req}); err != nil {
		t.Fatal(err)
	}
}

func TestSealHookOnResponseEdges(t *testing.T) {
	h := NewSealHook(nil)
	if err := h.OnResponse(context.Background(), nil, &mcp.Response{Raw: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 32)
	k := base64.StdEncoding.EncodeToString(raw)
	ring, _ := ParseKeyRing("k1:" + k)
	s := NewHMACSealer(ring, time.Hour, time.Now)
	h = NewSealHook(s)
	if err := h.OnResponse(context.Background(), &pipeline.Exchange{}, nil); err != nil {
		t.Fatal(err)
	}
	resp := &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"cursor":null}}`)}
	if err := h.OnResponse(context.Background(), &pipeline.Exchange{}, resp); err != nil {
		t.Fatal(err)
	}
	resp = &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"hasMore":true}}`)}
	if err := h.OnResponse(context.Background(), &pipeline.Exchange{}, resp); err != nil {
		t.Fatal(err)
	}
	resp = &mcp.Response{Raw: []byte(`{"jsonrpc":"2.0","id":1,"result":{"cursor":1}}`)}
	if err := h.OnResponse(context.Background(), &pipeline.Exchange{}, resp); err != nil {
		t.Fatal(err)
	}
	_ = json.RawMessage(nil)
}

func TestParseKeyRingKIDAndEmptyComma(t *testing.T) {
	if validKID("bad.kid") || validKID("") {
		t.Fatal("kid")
	}
	raw := make([]byte, 32)
	k := base64.URLEncoding.EncodeToString(raw)
	ring, err := ParseKeyRing("a:" + k + ",,")
	if err != nil || ring.ActiveKID != "a" {
		t.Fatal(err, ring)
	}
}

func TestBindingOfNil(t *testing.T) {
	if bindingOf(nil).RouteID != "" {
		t.Fatal("nil")
	}
}

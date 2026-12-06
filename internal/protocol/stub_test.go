package protocol

import (
	"context"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

func TestStubs(t *testing.T) {
	s := NewTransportStage(config.Protocol{})
	if s.Name() == "" || s.Phase() != pipeline.PhaseTransport {
		t.Fatal(s)
	}
	if err := s.Handle(context.Background(), &pipeline.Exchange{}); err != nil {
		t.Fatal(err)
	}
	h := NewDiscoverFilter(&config.Route{ID: "r"})
	if h.Applies(&pipeline.Exchange{}) {
		t.Fatal("discover stub must not force buffer")
	}
}

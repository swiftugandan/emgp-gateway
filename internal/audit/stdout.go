package audit

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"sync"
)

// StdoutSink writes JSON Lines to an io.Writer (os.Stdout by default).
type StdoutSink struct {
	w  io.Writer
	mu sync.Mutex
}

func NewStdoutSink(w io.Writer) *StdoutSink {
	if w == nil {
		w = os.Stdout
	}
	return &StdoutSink{w: w}
}

func (s *StdoutSink) Write(_ context.Context, e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	enc := json.NewEncoder(s.w)
	return enc.Encode(e)
}

func (s *StdoutSink) Close() error { return nil }

var _ Sink = (*StdoutSink)(nil)

package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
)

// fileSink appends one JSON object per line. Each Write reopens the path so
// a fail_closed operator action (chmod, replace the file with a directory)
// is observed on the next event rather than writing to a stale descriptor.
type fileSink struct {
	mu     sync.Mutex
	path   string
	closed bool
}

func newFileSink(path string) (*fileSink, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: audit.path is operator configuration, not request input.
	if err != nil {
		return nil, fmt.Errorf("audit: open %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("audit: close %q: %w", path, err)
	}
	return &fileSink{path: path}, nil
}

func (s *fileSink) Write(_ context.Context, e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("audit: file sink closed")
	}
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: audit.path is operator configuration, not request input.
	if err != nil {
		return fmt.Errorf("audit: open %q: %w", s.path, err)
	}
	encErr := json.NewEncoder(f).Encode(e)
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	return closeErr
}

func (s *fileSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

var _ Sink = (*fileSink)(nil)

package audit_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
)

func TestStdoutSinkCloseAndNilWriter(t *testing.T) {
	s := audit.NewStdoutSink(nil)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s = audit.NewStdoutSink(&buf)
	if err := s.Write(context.Background(), audit.Event{
		Time: time.Unix(0, 0).UTC(), Outcome: audit.OutcomeAllow, HTTPStatus: 200,
	}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("empty")
	}
}

package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
)

func TestStdoutSinkJSONL(t *testing.T) {
	var buf bytes.Buffer
	s := audit.NewStdoutSink(&buf)
	ev := audit.Event{
		Time:       time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
		RequestID:  "abc",
		RPCID:      "core-04",
		Outcome:    audit.OutcomeAllow,
		HTTPStatus: 200,
	}
	if err := s.Write(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(buf.String())
	var got audit.Event
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatal(err)
	}
	if got.RequestID != "abc" || got.RPCID != "core-04" || got.Outcome != audit.OutcomeAllow {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(line, "Authorization") {
		t.Fatal("header leaked into audit")
	}
}

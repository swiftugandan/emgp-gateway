package runner

import (
	"strings"
	"testing"
)

func TestParseSSEHeartbeatCommentsAndJSONData(t *testing.T) {
	input := ": heartbeat\n\nevent: message\ndata: {\"ok\":true}\n\n"
	var comments []string
	var events []sseEvent
	if err := parseSSE(strings.NewReader(input), func(c string) { comments = append(comments, c) }, func(ev sseEvent) bool {
		events = append(events, ev)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || !strings.Contains(comments[0], "heartbeat") {
		t.Fatalf("comments=%v", comments)
	}
	if len(events) != 1 || events[0].Event != "message" || events[0].Data != `{"ok":true}` {
		t.Fatalf("events=%+v", events)
	}
}

func TestParseSSECRLFAndMultilineData(t *testing.T) {
	input := "event: message\r\ndata: line1\r\ndata: line2\r\n\r\n"
	var events []sseEvent
	if err := parseSSE(strings.NewReader(input), nil, func(ev sseEvent) bool {
		events = append(events, ev)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Data != "line1\nline2" {
		t.Fatalf("events=%+v", events)
	}
}

func TestParseSSEStopsWhenCallbackReturnsFalse(t *testing.T) {
	input := "data: one\n\ndata: two\n\ndata: three\n\n"
	var n int
	if err := parseSSE(strings.NewReader(input), nil, func(ev sseEvent) bool {
		n++
		return n < 1
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("got %d events", n)
	}
}

func TestParseSSEIgnoresUnknownFieldsAndBOM(t *testing.T) {
	input := "\ufeffretry: 1000\ndata: ok\n\n"
	var events []sseEvent
	if err := parseSSE(strings.NewReader(input), nil, func(ev sseEvent) bool {
		events = append(events, ev)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Data != "ok" {
		t.Fatalf("events=%+v", events)
	}
}

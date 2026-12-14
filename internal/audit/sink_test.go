package audit_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
)

// fixtureJWT is a compact JWS assembled at init so the source tree never
// contains a JWT-shaped literal. It is not a credential.
var fixtureJWT = compactJWS(`{"alg":"none","typ":"JWT"}`, `{"sub":"audit-sink-test"}`, "not-a-signature")

func compactJWS(header, payload, sig string) string {
	enc := func(s string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(s))
	}
	return enc(header) + "." + enc(payload) + "." + enc(sig)
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) {
	return 0, errors.New("audit write failed")
}

func mustSink(t *testing.T, cfg config.Audit, w io.Writer) audit.Sink {
	t.Helper()
	s, err := audit.New(cfg, w)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func asReader(t *testing.T, s audit.Sink) audit.Reader {
	t.Helper()
	r, ok := s.(audit.Reader)
	if !ok {
		t.Fatal("sink does not implement Reader")
	}
	return r
}

func TestFileJSONLRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	s := mustSink(t, config.Audit{Sink: "file", Path: path, OnFailure: "fail_closed"}, nil)
	ev := audit.Event{
		Time:            time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
		RequestID:       "req-1",
		RPCID:           "42",
		Route:           "fixture",
		Method:          "tools/list",
		Name:            "echo",
		Outcome:         audit.OutcomeAllow,
		HTTPStatus:      200,
		UpstreamCalled:  true,
		DurationMS:      1.5,
		GatewayVersion:  "dev",
		ConfigDigest:    "abc",
		ProtocolVersion: "2026-07-28",
	}
	if err := s.Write(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	ev2 := ev
	ev2.RequestID = "req-2"
	ev2.Outcome = audit.OutcomeDeny
	ev2.Reason = "insufficient_scope"
	ev2.UpstreamCalled = false
	if err := s.Write(context.Background(), ev2); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	lines := readJSONL(t, path)
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	var got audit.Event
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Time.Equal(ev.Time) || got.RequestID != "req-1" || got.RPCID != "42" || got.Route != "fixture" {
		t.Fatalf("%+v", got)
	}
	if got.Outcome != audit.OutcomeAllow || !got.UpstreamCalled || got.Name != "echo" || got.Method != "tools/list" {
		t.Fatalf("%+v", got)
	}
	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatal(err)
	}
	if got.RequestID != "req-2" || got.Outcome != audit.OutcomeDeny || got.Reason != "insufficient_scope" {
		t.Fatalf("%+v", got)
	}

	s2 := mustSink(t, config.Audit{Sink: "file", Path: path, OnFailure: "fail_closed"}, nil)
	ev3 := ev
	ev3.RequestID = "req-3"
	if err := s2.Write(context.Background(), ev3); err != nil {
		t.Fatal(err)
	}
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}
	lines = readJSONL(t, path)
	if len(lines) != 3 {
		t.Fatalf("append lines = %d", len(lines))
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("perm %o", info.Mode().Perm())
	}
}

func TestFileSinkRequiresPath(t *testing.T) {
	if _, err := audit.New(config.Audit{Sink: "file"}, nil); err == nil {
		t.Fatal("expected error")
	}
	missing := filepath.Join(t.TempDir(), "missing-dir", "audit.jsonl")
	if _, err := audit.New(config.Audit{Sink: "file", Path: missing}, nil); err == nil {
		t.Fatal("expected open error")
	}
}

func TestRingRecentFiltersAndLimit(t *testing.T) {
	var buf bytes.Buffer
	s := mustSink(t, config.Audit{Sink: "stdout", OnFailure: "fail_closed"}, &buf)
	r := asReader(t, s)
	events := []audit.Event{
		{RequestID: "1", Route: "a", Outcome: audit.OutcomeAllow, HTTPStatus: 200},
		{RequestID: "2", Route: "b", Outcome: audit.OutcomeDeny, Reason: "insufficient_scope", HTTPStatus: 403},
		{RequestID: "3", Route: "a", Outcome: audit.OutcomeError, Reason: "upstream_unavailable", HTTPStatus: 502},
		{RequestID: "4", Route: "a", Outcome: audit.OutcomeDeny, Reason: "insufficient_scope", HTTPStatus: 403},
	}
	for _, e := range events {
		e.Time = time.Unix(1, 0).UTC()
		if err := s.Write(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	all := r.Recent(10, audit.Filter{})
	if ids := requestIDs(all); strings.Join(ids, ",") != "4,3,2,1" {
		t.Fatalf("all %v", ids)
	}
	one := r.Recent(1, audit.Filter{})
	if ids := requestIDs(one); strings.Join(ids, ",") != "4" {
		t.Fatalf("limit %v", ids)
	}
	byRoute := r.Recent(10, audit.Filter{Route: "a"})
	if ids := requestIDs(byRoute); strings.Join(ids, ",") != "4,3,1" {
		t.Fatalf("route %v", ids)
	}
	byOutcome := r.Recent(10, audit.Filter{Outcome: audit.OutcomeDeny})
	if ids := requestIDs(byOutcome); strings.Join(ids, ",") != "4,2" {
		t.Fatalf("outcome %v", ids)
	}
	byReason := r.Recent(10, audit.Filter{Reason: "upstream_unavailable"})
	if ids := requestIDs(byReason); strings.Join(ids, ",") != "3" {
		t.Fatalf("reason %v", ids)
	}
	combined := r.Recent(10, audit.Filter{Outcome: audit.OutcomeDeny, Route: "a", Reason: "insufficient_scope"})
	if ids := requestIDs(combined); strings.Join(ids, ",") != "4" {
		t.Fatalf("combined %v", ids)
	}
	if got := r.Recent(10, audit.Filter{Route: "missing"}); len(got) != 0 {
		t.Fatalf("missing %v", got)
	}
}

func TestRingDropsOldest(t *testing.T) {
	var buf bytes.Buffer
	s := mustSink(t, config.Audit{Sink: "stdout"}, &buf)
	r := asReader(t, s)
	n := audit.DefaultRingCapacity
	for i := 0; i < n+1; i++ {
		if err := s.Write(context.Background(), audit.Event{
			RequestID:  strconv.Itoa(i),
			Outcome:    audit.OutcomeAllow,
			HTTPStatus: 200,
		}); err != nil {
			t.Fatal(err)
		}
	}
	got := r.Recent(0, audit.Filter{})
	if len(got) != n {
		t.Fatalf("len %d", len(got))
	}
	if got[0].RequestID != strconv.Itoa(n) {
		t.Fatalf("newest %s", got[0].RequestID)
	}
	if got[len(got)-1].RequestID != "1" {
		t.Fatalf("oldest %s", got[len(got)-1].RequestID)
	}
}

func TestRedactSubjectAndTruncate(t *testing.T) {
	var buf bytes.Buffer
	s := mustSink(t, config.Audit{Sink: "stdout", RedactSubject: true}, &buf)
	name := strings.Repeat("n", maxNameProbe)
	rpc := strings.Repeat("r", maxRPCProbe)
	if err := s.Write(context.Background(), audit.Event{
		Subject:    "user:alice",
		Name:       name,
		RPCID:      rpc,
		Outcome:    audit.OutcomeAllow,
		HTTPStatus: 200,
	}); err != nil {
		t.Fatal(err)
	}
	line := buf.String()
	if strings.Contains(line, "alice") {
		t.Fatalf("subject leaked: %s", line)
	}
	got := asReader(t, s).Recent(1, audit.Filter{})
	if len(got) != 1 || got[0].Subject != "" || len(got[0].Name) != 256 || len(got[0].RPCID) != 128 {
		t.Fatalf("%+v name %d rpc %d", got, len(got[0].Name), len(got[0].RPCID))
	}

	buf.Reset()
	open := mustSink(t, config.Audit{Sink: "stdout"}, &buf)
	if err := open.Write(context.Background(), audit.Event{Subject: "user:alice", Outcome: audit.OutcomeAllow, HTTPStatus: 200}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "user:alice") {
		t.Fatalf("subject should be kept: %s", buf.String())
	}
}

func TestJWTNeverAppearsInJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	s := mustSink(t, config.Audit{Sink: "file", Path: path, OnFailure: "fail_closed"}, nil)
	ev := audit.Event{
		Time:         time.Unix(0, 0).UTC(),
		RequestID:    fixtureJWT,
		RPCID:        "id-" + fixtureJWT,
		TraceID:      fixtureJWT,
		Route:        "fixture",
		Method:       "tools/call",
		Name:         "tool-" + fixtureJWT,
		PrincipalKey: fixtureJWT,
		Subject:      fixtureJWT,
		ClientID:     "Bearer " + fixtureJWT,
		Reason:       "prefix " + fixtureJWT + " suffix",
		Stage:        fixtureJWT,
		Outcome:      audit.OutcomeAllow,
		HTTPStatus:   200,
	}
	if err := s.Write(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, fixtureJWT) || strings.Contains(text, "eyJ") {
		t.Fatalf("token leaked into JSONL: %s", text)
	}
	var obj map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(raw), &obj); err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"token", "authorization", "headers", "header", "body", "arguments", "args", "cursor", "cursors"} {
		if _, ok := obj[banned]; ok {
			t.Fatalf("banned field %s", banned)
		}
	}
	ringRaw, err := json.Marshal(asReader(t, s).Recent(5, audit.Filter{}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ringRaw), fixtureJWT) || strings.Contains(string(ringRaw), "eyJ") {
		t.Fatalf("token leaked into ring: %s", ringRaw)
	}
}

func TestFailOpenLogsAndFailClosedReturns(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	openSink := mustSink(t, config.Audit{Sink: "stdout", OnFailure: "fail_open"}, failWriter{})
	if err := openSink.Write(context.Background(), audit.Event{
		Subject:    fixtureJWT,
		Name:       fixtureJWT,
		Outcome:    audit.OutcomeAllow,
		HTTPStatus: 200,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "audit write failed") {
		t.Fatalf("log %s", logs.String())
	}
	if strings.Contains(logs.String(), fixtureJWT) || strings.Contains(logs.String(), "eyJ") {
		t.Fatalf("token leaked into log: %s", logs.String())
	}

	logs.Reset()
	closed := mustSink(t, config.Audit{Sink: "stdout", OnFailure: "fail_closed"}, failWriter{})
	if err := closed.Write(context.Background(), audit.Event{Outcome: audit.OutcomeAllow, HTTPStatus: 200, Subject: fixtureJWT}); err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(logs.String(), fixtureJWT) || strings.Contains(logs.String(), "eyJ") {
		t.Fatalf("token leaked into log: %s", logs.String())
	}
}

func TestEmptySinkDefaultsToStdout(t *testing.T) {
	var buf bytes.Buffer
	s := mustSink(t, config.Audit{}, &buf)
	if err := s.Write(context.Background(), audit.Event{RequestID: "z", Outcome: audit.OutcomeAllow, HTTPStatus: 200}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"request_id":"z"`) {
		t.Fatalf("%s", buf.String())
	}
	if asReader(t, s).Recent(1, audit.Filter{})[0].RequestID != "z" {
		t.Fatal("ring miss")
	}
}

func TestConcurrentRingAccess(t *testing.T) {
	s := mustSink(t, config.Audit{Sink: "stdout", OnFailure: "fail_open"}, io.Discard)
	r := asReader(t, s)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := s.Write(context.Background(), audit.Event{
				RequestID:  strconv.Itoa(i),
				Outcome:    audit.OutcomeAllow,
				HTTPStatus: 200,
			}); err != nil {
				t.Errorf("write: %v", err)
			}
			_ = r.Recent(5, audit.Filter{Outcome: audit.OutcomeAllow})
		}(i)
	}
	wg.Wait()
	if len(r.Recent(0, audit.Filter{})) != 32 {
		t.Fatalf("len %d", len(r.Recent(0, audit.Filter{})))
	}
}

func readJSONL(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(b))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func requestIDs(events []audit.Event) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.RequestID
	}
	return out
}

// OBS-03: a fail_closed file sink must observe operator actions that break
// the path (replace the file with a directory) on the next Write.
func TestFileSinkReopenObservesPathFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	s := mustSink(t, config.Audit{Sink: "file", Path: path, OnFailure: "fail_closed"}, nil)
	ev := audit.Event{RequestID: "ok", Outcome: audit.OutcomeAllow, HTTPStatus: 200}
	if err := s.Write(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(context.Background(), ev); err == nil {
		t.Fatal("expected write to fail after path became a directory")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(context.Background(), audit.Event{RequestID: "restored", Outcome: audit.OutcomeAllow, HTTPStatus: 200}); err != nil {
		t.Fatal(err)
	}
}

const (
	maxNameProbe = 300
	maxRPCProbe  = 200
)

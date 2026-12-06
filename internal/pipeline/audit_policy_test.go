package pipeline_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) {
	return 0, errors.New("audit write failed")
}

func newPolicySink(t *testing.T, onFailure string) audit.Sink {
	t.Helper()
	s, err := audit.New(config.Audit{Sink: "stdout", OnFailure: onFailure}, failWriter{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestFailClosedHidesSuccess(t *testing.T) {
	c := newChain(t, pipeline.ChainOptions{
		Forwarder: &fakeForwarder{},
		Audit:     newPolicySink(t, "fail_closed"),
		Logger:    discardLogger(),
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list")))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), `"result"`) || strings.Contains(rr.Body.String(), `"ok"`) {
		t.Fatalf("original success returned: %s", rr.Body.String())
	}
	assertAuditUnavailable(t, rr.Body.Bytes())
}

func TestFailClosedHidesStageError(t *testing.T) {
	var order []string
	fwd := &fakeForwarder{}
	c := newChain(t, pipeline.ChainOptions{
		Stages: []pipeline.Stage{orderStage{
			name:  "authn",
			phase: pipeline.PhaseAuthenticate,
			order: &order,
			err:   gwerr.InvalidRequest("nope", "fix it"),
		}},
		Forwarder: fwd,
		Audit:     newPolicySink(t, "fail_closed"),
		Logger:    discardLogger(),
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list")))
	if fwd.called.Load() != 0 {
		t.Fatal("forwarder ran")
	}
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "nope") || strings.Contains(rr.Body.String(), "invalid_request") {
		t.Fatalf("original error returned: %s", rr.Body.String())
	}
	assertAuditUnavailable(t, rr.Body.Bytes())
}

func TestFailOpenKeepsSuccess(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	c := newChain(t, pipeline.ChainOptions{
		Forwarder: &fakeForwarder{},
		Audit:     newPolicySink(t, "fail_open"),
	})
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/mcp", rpcBody("1", "tools/list")))
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"ok":true`) {
		t.Fatalf("success missing: %s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "audit_unavailable") {
		t.Fatalf("fail_open returned audit error: %s", rr.Body.String())
	}
	if !strings.Contains(logs.String(), "audit write failed") {
		t.Fatalf("expected sink log, got %s", logs.String())
	}
}

func assertAuditUnavailable(t *testing.T, body []byte) {
	t.Helper()
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  struct {
			Code int `json:"code"`
			Data struct {
				Reason    string `json:"reason"`
				Retryable bool   `json:"retryable"`
			} `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Result) != 0 {
		t.Fatalf("result present: %s", body)
	}
	if env.Error.Code != gwerr.RPCInternal || env.Error.Data.Reason != string(gwerr.ReasonAuditUnavailable) || !env.Error.Data.Retryable {
		t.Fatalf("%s", body)
	}
}

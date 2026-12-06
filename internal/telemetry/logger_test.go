package telemetry_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

func TestLoggerJSONAndLevels(t *testing.T) {
	var buf bytes.Buffer
	log := telemetry.NewLoggerTo(config.Log{Level: "debug", Format: "json"}, &buf)
	log.Debug("hi", "k", "v")
	if !strings.Contains(buf.String(), `"msg":"hi"`) {
		t.Fatalf("%s", buf.String())
	}
	buf.Reset()
	log = telemetry.NewLoggerTo(config.Log{Level: "error", Format: "text"}, &buf)
	log.Info("nope")
	if buf.Len() != 0 {
		t.Fatal(buf.String())
	}
	log = telemetry.NewLoggerTo(config.Log{Level: "warn", Format: "json"}, &buf)
	log.Warn("w")
	m, tr := telemetry.Noop()
	m.Counter("c", "h", "l").Add(1, "x")
	m.Histogram("h", "h", nil, "l").Observe(1, "x")
	ctx, span := tr.Start(context.Background(), "n")
	span.SetAttr("a", 1)
	span.End(nil)
	_ = ctx
	rr := httptest.NewRecorder()
	m.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rr.Code != 200 {
		t.Fatal(rr.Code)
	}
}

func TestNewLoggerDefault(t *testing.T) {
	if telemetry.NewLogger(config.Log{Level: "info", Format: "json"}) == nil {
		t.Fatal("logger")
	}
}

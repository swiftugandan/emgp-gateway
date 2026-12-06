package server_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

func TestMintedTokenNeverAppearsInLogsOrAudit(t *testing.T) {
	const token = "emgp-minted-token-DO-NOT-LOG-9f3c2a1b"
	up := testutil.NewFakeUpstream()
	defer up.Close()
	up.Handler = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`))
	}

	var logBuf, auditBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	sink := audit.NewStdoutSink(&auditBuf)
	route := config.Route{ID: "fixture", Path: "/mcp", Upstream: config.Upstream{URL: up.URL()}}
	fwd, err := proxy.NewForwarder(&route, proxy.NewNone(), proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	metrics, tracer := telemetry.Noop()
	chain, err := pipeline.NewChain(pipeline.ChainOptions{
		Forwarder: fwd,
		Audit:     sink,
		Logger:    logger,
		Metrics:   metrics,
		Tracer:    tracer,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", chain)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	body := `{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{}}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)

	if strings.Contains(logBuf.String(), token) {
		t.Fatal("token leaked into logs")
	}
	if strings.Contains(auditBuf.String(), token) {
		t.Fatal("token leaked into audit")
	}
}

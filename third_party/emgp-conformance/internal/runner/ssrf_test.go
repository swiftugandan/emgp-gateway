package runner

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/emgp-project/conformance/internal/fixture"
)

func TestROUTE01PassesWhenGatewayDoesNotFollowRedirects(t *testing.T) {
	fx := fixture.New()
	if err := fx.StartTraps(); err != nil {
		t.Fatal(err)
	}
	defer fx.CloseTraps()
	upstream := httptest.NewServer(fx.Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-01")
	requireStatus(t, got, "ROUTE-01", "PASS")
}

func TestROUTE01FailsWhenGatewayFollowsRedirectToTrap(t *testing.T) {
	fx := fixture.New()
	if err := fx.StartTraps(); err != nil {
		t.Fatal(err)
	}
	defer fx.CloseTraps()
	upstream := httptest.NewServer(fx.Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(followRedirects(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-01")
	requireStatus(t, got, "ROUTE-01", "FAIL")
}

func TestROUTE01SkipsWhenTrapIsNotStarted(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-01")
	requireStatus(t, got, "ROUTE-01", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("missing SSRF trap must never PASS ROUTE-01: %+v", got.Counts)
	}
}

func TestROUTE01FailsWhenGatewayDoesNotForward(t *testing.T) {
	fx := fixture.New()
	if err := fx.StartTraps(); err != nil {
		t.Fatal(err)
	}
	defer fx.CloseTraps()
	upstream := httptest.NewServer(fx.Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(echoStub()))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "ROUTE-01")
	requireStatus(t, got, "ROUTE-01", "FAIL")
}

func followRedirects(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	client := &http.Client{Timeout: 0}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		out, err := http.NewRequestWithContext(req.Context(), http.MethodPost, rawURL+"/mcp", bytes.NewReader(payload))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		out.Header = req.Header.Clone()
		resp, err := client.Do(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

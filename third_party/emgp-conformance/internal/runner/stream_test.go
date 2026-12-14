package runner

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"

	"github.com/emgp-project/conformance/internal/fixture"
)

func TestCORE07PassesAgainstStreamingProxy(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(streamForwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-07")
	requireStatus(t, got, "CORE-07", "PASS")
}

func TestCORE07FailsWhenGatewayCoalescesToJSON(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(coalesceSSEToJSON(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-07")
	requireStatus(t, got, "CORE-07", "FAIL")
}

func TestCORE07FailsWhenCancellationNotPropagated(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(ignoreClientDisconnect(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-07")
	requireStatus(t, got, "CORE-07", "FAIL")
}

func TestCORE07FailsWhenGatewayDoesNotForward(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(echoStub()))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-07")
	requireStatus(t, got, "CORE-07", "FAIL")
}

func TestCORE07FailsWhenGatewayBuffersWithoutBackpressure(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(bufferEntireUpstream(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "CORE-07")
	requireStatus(t, got, "CORE-07", "FAIL")
}

func streamForwardTo(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	upstreamURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(upstreamURL)
	proxy.FlushInterval = -1
	return proxy
}

func coalesceSSEToJSON(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	client := &http.Client{}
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
		raw, _ := io.ReadAll(resp.Body)
		body := lastJSONPayload(raw)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if len(body) == 0 {
			body = []byte(`{"jsonrpc":"2.0","id":"core-07-full","result":{"resultType":"complete","content":[{"type":"text","text":"coalesced"}]}}`)
		}
		_, _ = w.Write(body)
	})
}

func ignoreClientDisconnect(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	client := &http.Client{}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		out, err := http.NewRequestWithContext(context.Background(), http.MethodPost, rawURL+"/mcp", bytes.NewReader(payload))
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
		flusher, _ := w.(http.Flusher)
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		buf := make([]byte, 32<<10)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				_, _ = w.Write(buf[:n])
				if flusher != nil {
					flusher.Flush()
				}
			}
			if err != nil {
				return
			}
		}
	})
}

func bufferEntireUpstream(t *testing.T, rawURL string) http.Handler {
	t.Helper()
	client := &http.Client{}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		out, err := http.NewRequestWithContext(context.Background(), http.MethodPost, rawURL+"/mcp", bytes.NewReader(payload))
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
		raw, _ := io.ReadAll(resp.Body)
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(raw)
	})
}

func lastJSONPayload(raw []byte) []byte {
	chunks := bytes.Split(raw, []byte("\n"))
	var last []byte
	for _, line := range chunks {
		line = bytes.TrimSpace(line)
		if bytes.HasPrefix(line, []byte("data:")) {
			last = bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		}
	}
	return last
}

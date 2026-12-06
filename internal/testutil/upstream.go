package testutil

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
)

// FakeUpstream records inbound headers and echoes JSON-RPC ids.
type FakeUpstream struct {
	Server   *httptest.Server
	mu       sync.Mutex
	LastAuth string
	LastName string
	Hits     int
	Handler  http.HandlerFunc
}

func NewFakeUpstream() *FakeUpstream {
	f := &FakeUpstream{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.Hits++
		f.LastAuth = r.Header.Get("Authorization")
		f.LastName = r.Header.Get("Mcp-Name")
		f.mu.Unlock()
		if f.Handler != nil {
			f.Handler(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if len(body) == 0 {
			body = []byte(`{"jsonrpc":"2.0","id":null,"result":{}}`)
		}
		_, _ = w.Write(body) // tests that need a result use Handler
	}))
	return f
}

func (f *FakeUpstream) Close() {
	f.Server.Close()
}

func (f *FakeUpstream) URL() string { return f.Server.URL }

func (f *FakeUpstream) RequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Hits
}

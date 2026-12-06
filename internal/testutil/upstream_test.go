package testutil_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/testutil"
)

func TestFakeUpstreamAndAuthenticator(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	resp, err := http.Post(up.URL(), "application/json", strings.NewReader(`{"jsonrpc":"2.0"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if up.RequestCount() != 1 {
		t.Fatal(up.RequestCount())
	}
	p := &identity.Principal{Subject: "a"}
	f := testutil.FakeAuthenticator{Principal: p}
	got, err := f.Authenticate(context.TODO(), nil, &config.Route{})
	if err != nil || got != p {
		t.Fatal(got, err)
	}
}

func TestFakeUpstreamCustomHandler(t *testing.T) {
	up := testutil.NewFakeUpstream()
	defer up.Close()
	up.Handler = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}
	resp, err := http.Post(up.URL(), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatal(resp.StatusCode)
	}
}

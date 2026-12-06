package config_test

import (
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

func TestValidateGoldenMessages(t *testing.T) {
	raw := strings.Replace(validJSON(), `"resource": "http://127.0.0.1:8080/mcp"`, `"resource": "not-a-url"`, 1)
	_, err := config.Parse([]byte(raw))
	if err == nil {
		t.Fatal("expected error")
	}
	got := err.Error()
	want := "servers[0].resource: must be an absolute https URL (http allowed only for loopback); hint: set it to the public URL clients use."
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

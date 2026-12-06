package telemetry

import (
	"context"
	"net/http"
	"regexp"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

var generatedTraceparent = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

func TestValidTraceparent(t *testing.T) {
	ok := "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"
	if !ValidTraceparent(ok) {
		t.Fatal("expected valid")
	}
	for _, bad := range []string{
		"",
		"00-00000000000000000000000000000000-0123456789abcdef-01",
		"00-0123456789abcdef0123456789abcdef-0000000000000000-01",
		"00-0123456789ABCDEF0123456789ABCDEF-0123456789abcdef-01",
		"ff-0123456789abcdef0123456789abcdef-0123456789abcdef-01",
		"not-a-traceparent",
		"00-0123456789abcdef0123456789abcdef-0123456789abcdef-01-extra",
	} {
		if ValidTraceparent(bad) {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestTracerKeepsValidAndGeneratesMissing(t *testing.T) {
	_, tr := New(config.Telemetry{Tracing: ""})
	const inbound = "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"
	ctx, _ := tr.Start(WithTraceparent(context.Background(), inbound), "pipeline")
	got, ok := TraceparentFromContext(ctx)
	if !ok || got != inbound {
		t.Fatalf("kept %q ok=%v", got, ok)
	}

	ctx, _ = tr.Start(context.Background(), "pipeline")
	got, ok = TraceparentFromContext(ctx)
	if !ok || !generatedTraceparent.MatchString(got) {
		t.Fatalf("generated %q", got)
	}
	if got[3:35] == "00000000000000000000000000000000" || got[36:52] == "0000000000000000" {
		t.Fatalf("zero id %q", got)
	}

	ctx, _ = tr.Start(WithTraceparent(context.Background(), "bad"), "pipeline")
	got, _ = TraceparentFromContext(ctx)
	if !generatedTraceparent.MatchString(got) || got == "bad" {
		t.Fatalf("replaced %q", got)
	}
}

func TestTracingOtherIsNoop(t *testing.T) {
	_, tr := New(config.Telemetry{Tracing: "none"})
	ctx, sp := tr.Start(context.Background(), "pipeline")
	sp.End(nil)
	if _, ok := TraceparentFromContext(ctx); ok {
		t.Fatal("noop tracer stored a traceparent")
	}
}

func TestInjectHTTP(t *testing.T) {
	const inbound = "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"
	h := make(http.Header)
	h.Set("traceparent", "not-valid")
	InjectHTTP(WithTraceparent(context.Background(), inbound), h)
	if h.Get("traceparent") != inbound {
		t.Fatalf("inject %q", h.Get("traceparent"))
	}
	h = make(http.Header)
	h.Set("traceparent", inbound)
	InjectHTTP(context.Background(), h)
	if h.Get("traceparent") != inbound {
		t.Fatal("inject must leave the header when context has none")
	}
	InjectHTTP(context.Background(), nil)
}

package telemetry

import (
	"context"
	"net/http"
)

type noopCounter struct{}

func (noopCounter) Add(float64, ...string) {}

type noopHistogram struct{}

func (noopHistogram) Observe(float64, ...string) {}

type noopMetrics struct{}

func (noopMetrics) Counter(string, string, ...string) Counter { return noopCounter{} }

func (noopMetrics) Histogram(string, string, []float64, ...string) Histogram {
	return noopHistogram{}
}

func (noopMetrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.WriteHeader(http.StatusOK)
	})
}

type noopSpan struct{}

func (noopSpan) SetAttr(string, any) {}
func (noopSpan) End(error)           {}

type noopTracer struct{}

func (noopTracer) Start(ctx context.Context, _ string) (context.Context, Span) {
	return ctx, noopSpan{}
}

// Noop returns metrics and a tracer that drop every observation.
func Noop() (Metrics, Tracer) {
	return noopMetrics{}, noopTracer{}
}

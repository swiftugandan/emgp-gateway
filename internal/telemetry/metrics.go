package telemetry

import (
	"context"
	"net/http"
)

type Counter interface {
	Add(delta float64, labelValues ...string)
}

type Histogram interface {
	Observe(v float64, labelValues ...string)
}

type Metrics interface {
	Counter(name, help string, labelNames ...string) Counter
	Histogram(name, help string, buckets []float64, labelNames ...string) Histogram
	Handler() http.Handler
}

type Span interface {
	SetAttr(k string, v any)
	End(err error)
}

type Tracer interface {
	Start(ctx context.Context, name string) (context.Context, Span)
}

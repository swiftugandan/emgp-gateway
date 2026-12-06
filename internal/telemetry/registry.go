package telemetry

import (
	"bytes"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

const prometheusContentType = "text/plain; version=0.0.4; charset=utf-8"

// Prometheus default latency buckets (seconds), plus +Inf at exposition time.
var defaultBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}

const (
	metricRequests         = "emgp_requests_total"
	metricRequestDuration  = "emgp_request_duration_seconds"
	metricUpstreamDuration = "emgp_upstream_duration_seconds"
	metricJWKSRefresh      = "emgp_jwks_refresh_total"
	metricAuditFailures    = "emgp_audit_write_failures_total"

	helpRequests         = "MCP requests handled"
	helpRequestDuration  = "MCP request duration"
	helpUpstreamDuration = "Upstream forward duration in seconds"
	helpJWKSRefresh      = "JWKS refresh attempts"
	helpAuditFailures    = "Audit sink write failures"
)

type metricKind int

const (
	kindCounter metricKind = iota
	kindHistogram
)

// registry is a stdlib Prometheus text exposition registry.
// Families are pre-registered so a scrape shows every name at zero.
type registry struct {
	mu     sync.Mutex
	order  []*family
	byName map[string]*family
}

type family struct {
	name       string
	help       string
	kind       metricKind
	labelNames []string
	buckets    []float64
	series     map[string]*series
}

type series struct {
	values []string
	value  float64
	// histBuckets is exclusive counts, last index is +Inf.
	histBuckets []uint64
	sum         float64
	count       uint64
}

type counterHandle struct {
	g    *registry
	name string
}

type histHandle struct {
	g    *registry
	name string
}

func newRegistry() *registry {
	g := &registry{byName: make(map[string]*family)}
	g.Counter(metricRequests, helpRequests, "route", "method", "outcome", "reason")
	g.Histogram(metricRequestDuration, helpRequestDuration, nil, "route", "method")
	g.Histogram(metricUpstreamDuration, helpUpstreamDuration, nil, "route")
	g.Counter(metricJWKSRefresh, helpJWKSRefresh, "issuer", "result")
	g.Counter(metricAuditFailures, helpAuditFailures)
	return g
}

// New returns a Prometheus text registry when cfg.Metrics is true, otherwise
// Noop metrics. The tracer speaks W3C traceparent when cfg.Tracing is "w3c"
// or empty, and drops spans for any other value.
func New(cfg config.Telemetry) (Metrics, Tracer) {
	var m Metrics = noopMetrics{}
	if cfg.Metrics {
		m = newRegistry()
	}
	tracing := cfg.Tracing
	if tracing == "" {
		tracing = "w3c"
	}
	var t Tracer = noopTracer{}
	if tracing == "w3c" {
		t = w3cTracer{}
	}
	return m, t
}

func (g *registry) Counter(name, help string, labelNames ...string) Counter {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.byName[name]; ok {
		return &counterHandle{g: g, name: name}
	}
	f := &family{
		name:       name,
		help:       help,
		kind:       kindCounter,
		labelNames: append([]string(nil), labelNames...),
		series:     make(map[string]*series),
	}
	if len(labelNames) == 0 {
		f.series[""] = &series{}
	}
	g.byName[name] = f
	g.order = append(g.order, f)
	return &counterHandle{g: g, name: name}
}

func (g *registry) Histogram(name, help string, buckets []float64, labelNames ...string) Histogram {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.byName[name]; ok {
		return &histHandle{g: g, name: name}
	}
	f := &family{
		name:       name,
		help:       help,
		kind:       kindHistogram,
		labelNames: append([]string(nil), labelNames...),
		buckets:    normalizeBuckets(buckets),
		series:     make(map[string]*series),
	}
	g.byName[name] = f
	g.order = append(g.order, f)
	return &histHandle{g: g, name: name}
}

func normalizeBuckets(buckets []float64) []float64 {
	src := buckets
	if len(src) == 0 {
		src = defaultBuckets
	}
	out := make([]float64, 0, len(src))
	for _, b := range src {
		if b < 0 || math.IsNaN(b) || math.IsInf(b, 0) {
			continue
		}
		out = append(out, b)
	}
	if len(out) == 0 {
		out = append(out, defaultBuckets...)
	}
	sort.Float64s(out)
	uniq := out[:0]
	for i, b := range out {
		if i > 0 && b == out[i-1] {
			continue
		}
		uniq = append(uniq, b)
	}
	return uniq
}

func (c *counterHandle) Add(delta float64, labelValues ...string) {
	c.g.mu.Lock()
	defer c.g.mu.Unlock()
	f := c.g.byName[c.name]
	if f == nil || f.kind != kindCounter {
		return
	}
	vals := align(f.labelNames, labelValues)
	key := strings.Join(vals, "\xff")
	s := f.series[key]
	if s == nil {
		s = &series{values: vals}
		f.series[key] = s
	}
	s.value += delta
}

func (h *histHandle) Observe(v float64, labelValues ...string) {
	h.g.mu.Lock()
	defer h.g.mu.Unlock()
	f := h.g.byName[h.name]
	if f == nil || f.kind != kindHistogram {
		return
	}
	vals := align(f.labelNames, labelValues)
	key := strings.Join(vals, "\xff")
	s := f.series[key]
	if s == nil {
		s = &series{values: vals, histBuckets: make([]uint64, len(f.buckets)+1)}
		f.series[key] = s
	}
	s.sum += v
	s.count++
	placed := false
	for i, bound := range f.buckets {
		if v <= bound {
			s.histBuckets[i]++
			placed = true
			break
		}
	}
	if !placed {
		s.histBuckets[len(f.buckets)]++
	}
}

func align(names, values []string) []string {
	out := make([]string, len(names))
	for i := range names {
		if i < len(values) {
			out[i] = values[i]
		}
	}
	return out
}

func (g *registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body := g.gather()
		w.Header().Set("Content-Type", prometheusContentType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
}

func (g *registry) gather() []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	var b bytes.Buffer
	for _, f := range g.order {
		writeFamily(&b, f)
	}
	return b.Bytes()
}

func writeFamily(b *bytes.Buffer, f *family) {
	b.WriteString("# HELP ")
	b.WriteString(f.name)
	b.WriteByte(' ')
	b.WriteString(escapeHelp(f.help))
	b.WriteByte('\n')
	b.WriteString("# TYPE ")
	b.WriteString(f.name)
	b.WriteByte(' ')
	if f.kind == kindHistogram {
		b.WriteString("histogram\n")
		writeHistogram(b, f)
		return
	}
	b.WriteString("counter\n")
	writeCounter(b, f)
}

func writeCounter(b *bytes.Buffer, f *family) {
	keys := seriesKeys(f)
	for _, k := range keys {
		s := f.series[k]
		b.WriteString(f.name)
		writeLabels(b, f.labelNames, s.values)
		b.WriteByte(' ')
		b.Write(strconv.AppendFloat(nil, s.value, 'f', -1, 64))
		b.WriteByte('\n')
	}
}

func writeHistogram(b *bytes.Buffer, f *family) {
	keys := seriesKeys(f)
	for _, k := range keys {
		s := f.series[k]
		var cum uint64
		for i, bound := range f.buckets {
			cum += s.histBuckets[i]
			writeHistSample(b, f.name+"_bucket", f.labelNames, s.values, bound, cum, false)
		}
		cum += s.histBuckets[len(f.buckets)]
		writeHistSample(b, f.name+"_bucket", f.labelNames, s.values, 0, cum, true)
		b.WriteString(f.name)
		b.WriteString("_sum")
		writeLabels(b, f.labelNames, s.values)
		b.WriteByte(' ')
		b.Write(strconv.AppendFloat(nil, s.sum, 'f', -1, 64))
		b.WriteByte('\n')
		b.WriteString(f.name)
		b.WriteString("_count")
		writeLabels(b, f.labelNames, s.values)
		b.WriteByte(' ')
		b.Write(strconv.AppendUint(nil, s.count, 10))
		b.WriteByte('\n')
	}
}

func writeHistSample(b *bytes.Buffer, name string, labelNames, values []string, bound float64, cum uint64, inf bool) {
	b.WriteString(name)
	names := append(append([]string(nil), labelNames...), "le")
	vals := append(append([]string(nil), values...), "")
	if inf {
		vals[len(vals)-1] = "+Inf"
	} else {
		vals[len(vals)-1] = string(strconv.AppendFloat(nil, bound, 'f', -1, 64))
	}
	writeLabels(b, names, vals)
	b.WriteByte(' ')
	b.Write(strconv.AppendUint(nil, cum, 10))
	b.WriteByte('\n')
}

func seriesKeys(f *family) []string {
	keys := make([]string, 0, len(f.series))
	for k := range f.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeLabels(b *bytes.Buffer, names, values []string) {
	if len(names) == 0 {
		return
	}
	idx := make([]int, len(names))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(i, j int) bool { return names[idx[i]] < names[idx[j]] })
	b.WriteByte('{')
	for n, j := range idx {
		if n > 0 {
			b.WriteByte(',')
		}
		b.WriteString(names[j])
		b.WriteString(`="`)
		b.WriteString(escapeLabel(values[j]))
		b.WriteByte('"')
	}
	b.WriteByte('}')
}

func escapeLabel(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func escapeHelp(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

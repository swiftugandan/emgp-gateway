package pipeline

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/version"
)

const defaultMaxRequestBytes int64 = 1 << 20
const maxRPCIDBytes = 128
const maxNameBytes = 256

type Chain struct {
	stages         []Stage
	hooks          []ResponseHook
	forwarder      Forwarder
	audit          audit.Sink
	metrics        telemetry.Metrics
	tracer         telemetry.Tracer
	logger         *slog.Logger
	maxBytes       func(*config.Route) int64
	digest         string
	gatewayVersion string
	requests       telemetry.Counter
	duration       telemetry.Histogram
	upstream       telemetry.Histogram
	auditFailures  telemetry.Counter
}

func NewChain(opts ChainOptions) (*Chain, error) {
	if opts.Forwarder == nil {
		return nil, fmt.Errorf("pipeline: Forwarder is required")
	}
	for _, s := range opts.Stages {
		if s == nil {
			return nil, fmt.Errorf("pipeline: nil stage")
		}
		switch s.Phase() {
		case PhaseAuthenticate, PhaseTransport, PhaseAuthorize, PhaseExtensions:
		default:
			return nil, fmt.Errorf("pipeline: stage %q has unknown phase %d", s.Name(), s.Phase())
		}
	}
	stages := append([]Stage(nil), opts.Stages...)
	sort.SliceStable(stages, func(i, j int) bool {
		return stages[i].Phase() < stages[j].Phase()
	})
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	metrics, tracer := opts.Metrics, opts.Tracer
	if metrics == nil || tracer == nil {
		nMetrics, nTracer := telemetry.Noop()
		if metrics == nil {
			metrics = nMetrics
		}
		if tracer == nil {
			tracer = nTracer
		}
	}
	gwVer := opts.GatewayVersion
	if gwVer == "" {
		gwVer = version.Version
	}
	c := &Chain{
		stages:         stages,
		hooks:          append([]ResponseHook(nil), opts.Hooks...),
		forwarder:      opts.Forwarder,
		audit:          opts.Audit,
		metrics:        metrics,
		tracer:         tracer,
		logger:         logger,
		maxBytes:       opts.MaxRequestBytes,
		digest:         opts.ConfigDigest,
		gatewayVersion: gwVer,
	}
	c.requests = metrics.Counter("emgp_requests_total", "MCP requests handled", "route", "method", "outcome", "reason")
	c.duration = metrics.Histogram("emgp_request_duration_seconds", "MCP request duration", nil, "route", "method")
	c.upstream = metrics.Histogram("emgp_upstream_duration_seconds", "Upstream forward duration in seconds", nil, "route")
	c.auditFailures = metrics.Counter("emgp_audit_write_failures_total", "Audit sink write failures")
	return c, nil
}

func (c *Chain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	ctx := r.Context()
	ex := &Exchange{
		RequestID:    newRequestID(),
		TraceID:      traceIDFrom(r),
		Received:     start,
		HTTP:         r,
		Transport:    ReadTransportHeaders(r),
		ConfigDigest: c.digest,
	}
	if route, ok := RouteFromContext(ctx); ok {
		ex.Route = route
	}

	if tp := r.Header.Get("traceparent"); telemetry.ValidTraceparent(tp) {
		ctx = telemetry.WithTraceparent(ctx, tp)
	}
	ctx, span := c.tracer.Start(ctx, "pipeline")
	defer func() { span.End(nil) }()
	if ex.TraceID == "" {
		if tp, ok := telemetry.TraceparentFromContext(ctx); ok {
			ex.TraceID = traceIDFromHeader(tp)
		}
	}

	if r.Method != http.MethodPost {
		ge := gwerr.InvalidRequest("method not allowed", "POST JSON-RPC to this path.")
		ge.HTTPStatus = http.StatusMethodNotAllowed
		c.finish(ctx, w, ex, start, ge, "", "method_not_allowed")
		return
	}

	limit := defaultMaxRequestBytes
	if c.maxBytes != nil {
		limit = c.maxBytes(ex.Route)
	}
	if limit <= 0 {
		limit = defaultMaxRequestBytes
	}

	r.Body = http.MaxBytesReader(w, r.Body, limit)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			// The limit fires before parse. The id is usually in the prefix
			// already read; keep it so a denial can be matched by rpc_id.
			// The partial body is not stored.
			if id := rpcIDFromPrefix(body); id != nil {
				ex.Req = &mcp.Request{ID: id}
			}
			c.finish(ctx, w, ex, start, gwerr.RequestTooLarge(), "read", string(gwerr.ReasonRequestTooLarge))
			return
		}
		c.finish(ctx, w, ex, start, gwerr.InvalidRequest("unable to read request body", "Retry with a complete JSON body."), "read", string(gwerr.ReasonInvalidRequest))
		return
	}

	if err := c.runPhase(ctx, ex, PhaseAuthenticate); err != nil {
		// Auth runs before parse (bearer is on the request). Keep jsonrpc
		// id from the already-read body so --audit can match by rpc_id.
		if id := extractID(body); len(id) > 0 && string(bytes.TrimSpace(id)) != "null" {
			ex.Req = &mcp.Request{ID: id}
		}
		c.finish(ctx, w, ex, start, err, stageName(err, "authenticate"), reasonOf(err))
		return
	}

	req, err := mcp.ParseRequest(body)
	if err != nil {
		if req == nil {
			req = &mcp.Request{Raw: body, ID: extractID(body)}
		}
		ex.Req = req
		c.finish(ctx, w, ex, start, err, "parse", reasonOf(err))
		return
	}
	ex.Req = req

	for _, phase := range []Phase{PhaseTransport, PhaseAuthorize, PhaseExtensions} {
		if err := c.runPhase(ctx, ex, phase); err != nil {
			c.finish(ctx, w, ex, start, err, stageName(err, phaseLabel(phase)), reasonOf(err))
			return
		}
	}

	buffer := false
	for _, h := range c.hooks {
		if h != nil && h.Applies(ex) {
			buffer = true
			break
		}
	}

	fwdStart := time.Now()
	resp, err := c.forwarder.Forward(ctx, ex, buffer)
	c.observeUpstream(ex, fwdStart)
	if err != nil {
		c.finish(ctx, w, ex, start, err, "forwarder", reasonOf(err))
		return
	}
	if resp != nil && resp.HTTPStatus != 0 {
		ex.UpstreamCalled = true
	}

	for _, h := range c.hooks {
		if h == nil || !h.Applies(ex) {
			continue
		}
		if err := h.OnResponse(ctx, ex, resp); err != nil {
			c.finish(ctx, w, ex, start, err, h.Name(), reasonOf(err))
			return
		}
	}

	status := http.StatusOK
	if resp != nil && resp.HTTPStatus != 0 {
		status = resp.HTTPStatus
	}
	// Emit before the client response so a sink error can still become 503.
	if err := c.emitAudit(ctx, ex, start, audit.OutcomeAllow, "", "forwarder", status, 0); err != nil {
		c.writeAuditUnavailable(w, ex, start)
		return
	}
	if err := mcp.WriteResponse(w, resp); err != nil {
		c.logger.Error("write response", "err", err, "request_id", ex.RequestID)
		return
	}
	c.observe(ex, "allow", "", start)
}

func (c *Chain) runPhase(ctx context.Context, ex *Exchange, phase Phase) error {
	for _, s := range c.stages {
		if s.Phase() != phase {
			continue
		}
		if err := s.Handle(ctx, ex); err != nil {
			return stageError{stage: s.Name(), err: err}
		}
	}
	return nil
}

type stageError struct {
	stage string
	err   error
}

func (e stageError) Error() string { return e.err.Error() }
func (e stageError) Unwrap() error { return e.err }

func (c *Chain) finish(ctx context.Context, w http.ResponseWriter, ex *Exchange, start time.Time, err error, stage, reason string) {
	ge := gwerr.Internal(err)
	var se stageError
	if errors.As(err, &se) {
		if stage == "" {
			stage = se.stage
		}
		ge = gwerr.Internal(se.err)
	}
	outcome := audit.OutcomeDeny
	if ge.HTTPStatus >= 500 {
		outcome = audit.OutcomeError
	}
	if err := c.emitAudit(ctx, ex, start, outcome, string(ge.Reason), stage, ge.HTTPStatus, ge.RPCCode); err != nil {
		c.writeAuditUnavailable(w, ex, start)
		return
	}
	var id json.RawMessage
	if ex.Req != nil {
		id = ex.Req.ID
	}
	mcp.WriteError(w, id, ex.RequestID, ge)
	if reason == "" {
		reason = string(ge.Reason)
	}
	c.observe(ex, string(outcome), reason, start)
}

func (c *Chain) writeAuditUnavailable(w http.ResponseWriter, ex *Exchange, start time.Time) {
	ge := gwerr.AuditUnavailable()
	var id json.RawMessage
	if ex.Req != nil {
		id = ex.Req.ID
	}
	mcp.WriteError(w, id, ex.RequestID, ge)
	c.observe(ex, string(audit.OutcomeError), string(ge.Reason), start)
}

func (c *Chain) emitAudit(ctx context.Context, ex *Exchange, start time.Time, outcome audit.Outcome, reason, stage string, httpStatus, rpcCode int) error {
	if c.audit == nil {
		return nil
	}
	ev := audit.Event{
		Time:           time.Now().UTC(),
		RequestID:      ex.RequestID,
		TraceID:        ex.TraceID,
		Outcome:        outcome,
		Reason:         reason,
		Stage:          stage,
		HTTPStatus:     httpStatus,
		RPCCode:        rpcCode,
		UpstreamCalled: ex.UpstreamCalled,
		DurationMS:     float64(time.Since(start).Microseconds()) / 1000,
		GatewayVersion: c.gatewayVersion,
		ConfigDigest:   ex.ConfigDigest,
	}
	if ex.Route != nil {
		ev.Route = ex.Route.ID
	}
	if ex.Req != nil {
		ev.Method = ex.Req.Method
		ev.RPCID = rpcIDString(ex.Req.ID)
		if param, _ := mcp.NameParam(ex.Req.Method); param != "" {
			if name, ok := ex.Req.StringParam(param); ok {
				ev.Name = truncate(name, maxNameBytes)
			}
		}
		if meta, err := ex.Req.Meta(); err == nil {
			ev.ProtocolVersion = meta.ProtocolVersion
		}
	}
	if ev.ProtocolVersion == "" {
		ev.ProtocolVersion = ex.Transport.ProtocolVersion
	}
	if ex.Principal != nil {
		ev.PrincipalKey = ex.Principal.Key()
		ev.Subject = ex.Principal.Subject
		ev.ClientID = ex.Principal.ClientID
		ev.PrincipalType = string(ex.Principal.Type)
	}
	if err := c.audit.Write(ctx, ev); err != nil {
		c.logger.Error("audit write failed", "err", err, "request_id", ex.RequestID)
		if c.auditFailures != nil {
			c.auditFailures.Add(1)
		}
		return err
	}
	return nil
}

func (c *Chain) observe(ex *Exchange, outcome, reason string, start time.Time) {
	routeID, method := "", ""
	if ex.Route != nil {
		routeID = ex.Route.ID
	}
	if ex.Req != nil {
		method = ex.Req.Method
	}
	if c.requests != nil {
		c.requests.Add(1, routeID, method, outcome, reason)
	}
	if c.duration != nil {
		c.duration.Observe(time.Since(start).Seconds(), routeID, method)
	}
}

func (c *Chain) observeUpstream(ex *Exchange, start time.Time) {
	if c.upstream == nil {
		return
	}
	routeID := ""
	if ex != nil && ex.Route != nil {
		routeID = ex.Route.ID
	}
	c.upstream.Observe(time.Since(start).Seconds(), routeID)
}

type routeCtxKey struct{}

func WithRoute(ctx context.Context, route *config.Route) context.Context {
	return context.WithValue(ctx, routeCtxKey{}, route)
}

func RouteFromContext(ctx context.Context) (*config.Route, bool) {
	route, ok := ctx.Value(routeCtxKey{}).(*config.Route)
	return route, ok
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func traceIDFrom(r *http.Request) string {
	if r == nil {
		return ""
	}
	return traceIDFromHeader(r.Header.Get("traceparent"))
}

func traceIDFromHeader(tp string) string {
	if tp == "" {
		return ""
	}
	parts := strings.Split(tp, "-")
	if len(parts) >= 3 {
		return parts[1]
	}
	return ""
}

// rpcIDFromPrefix reads a top-level JSON-RPC id from b, including when b was
// cut off by MaxBytesReader. A full unmarshal fails on a truncated object; a
// token walk still returns id when that field was fully read.
func rpcIDFromPrefix(b []byte) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil
	}
	for {
		keyTok, err := dec.Token()
		if err != nil {
			return nil
		}
		if keyTok == json.Delim('}') {
			return nil
		}
		key, ok := keyTok.(string)
		if !ok || key == "" {
			return nil
		}
		if key == "id" {
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil || string(bytes.TrimSpace(raw)) == "null" {
				return nil
			}
			return append(json.RawMessage(nil), raw...)
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil
		}
	}
}

func extractID(b []byte) json.RawMessage {
	var probe struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(b, &probe) != nil || len(probe.ID) == 0 {
		return json.RawMessage("null")
	}
	return probe.ID
}

func rpcIDString(id json.RawMessage) string {
	if len(id) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(id, &s) == nil {
		return truncate(s, maxRPCIDBytes)
	}
	return truncate(string(id), maxRPCIDBytes)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func reasonOf(err error) string {
	if ge, ok := gwerr.As(err); ok {
		return string(ge.Reason)
	}
	var se stageError
	if errors.As(err, &se) {
		if ge, ok := gwerr.As(se.err); ok {
			return string(ge.Reason)
		}
	}
	return string(gwerr.ReasonInternalError)
}

func stageName(err error, fallback string) string {
	var se stageError
	if errors.As(err, &se) && se.stage != "" {
		return se.stage
	}
	return fallback
}

func phaseLabel(p Phase) string {
	switch p {
	case PhaseAuthenticate:
		return "authenticate"
	case PhaseTransport:
		return "transport"
	case PhaseAuthorize:
		return "authorize"
	case PhaseExtensions:
		return "extensions"
	default:
		return "pipeline"
	}
}

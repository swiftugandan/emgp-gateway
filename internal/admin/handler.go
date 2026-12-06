// Package admin is the read-only JSON API under /admin/v1.
// It does not serve HTML.
package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/version"
)

const (
	defaultAuditLimit = 100
	maxAuditLimit     = 1000
	maxFilterLen      = 256
	maxReportBytes    = 4 << 20
)

// Handler serves GET /admin/v1/status, /admin/v1/audit, and /admin/v1/conformance.
// The server package allows loopback, or a bearer token when TLS is configured.
type Handler struct {
	StartedAt  time.Time
	LoadConfig func() *config.Config
	// AuditReader is called per request. Nil means there is no ring.
	AuditReader func() audit.Reader
	// Probe is a TCP reachability check. It must not POST to upstream /mcp.
	// A nil Probe reports the dial as failed.
	Probe func(upstreamURL string) (reachable bool, lastError string)
}

type statusResponse struct {
	Version      string        `json:"version"`
	Commit       string        `json:"commit"`
	StartedAt    time.Time     `json:"started_at"`
	ConfigDigest string        `json:"config_digest"`
	Routes       []routeStatus `json:"routes"`
	Auth         authStatus    `json:"auth"`
}

type routeStatus struct {
	ID         string         `json:"id"`
	Path       string         `json:"path"`
	Resource   string         `json:"resource"`
	Upstream   upstreamStatus `json:"upstream"`
	Extensions []string       `json:"extensions"`
}

type upstreamStatus struct {
	Origin    string `json:"origin"`
	Reachable bool   `json:"reachable"`
	LastError string `json:"last_error,omitempty"`
}

type authStatus struct {
	Issuers []issuerStatus `json:"issuers"`
}

type issuerStatus struct {
	Issuer        string   `json:"issuer"`
	JWKSFetchedAt string   `json:"jwks_fetched_at"`
	KeyIDs        []string `json:"key_ids"`
}

type auditResponse struct {
	Events []audit.Event `json:"events"`
}

type apiError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// Status writes version, routes, extension names, and authorization servers.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r) {
		return
	}
	out := statusResponse{
		Version:   version.Version,
		Commit:    version.Commit,
		StartedAt: h.started(),
		Routes:    []routeStatus{},
		Auth:      authStatus{Issuers: []issuerStatus{}},
	}
	cfg := h.config()
	if cfg != nil {
		out.ConfigDigest = cfg.Digest()
		out.Routes = routeStatuses(cfg.Servers, h.probe)
		out.Auth.Issuers = issuerStatuses(cfg.Auth)
	}
	writeJSON(w, http.StatusOK, out)
}

// Audit writes recent ring events. limit defaults to 100 and is capped at 1000.
func (h *Handler) Audit(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r) {
		return
	}
	limit, filter, err := parseAuditQuery(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{
			Error:   "invalid_query",
			Message: err.message,
			Hint:    err.hint,
		})
		return
	}
	events := []audit.Event{}
	if reader := h.reader(); reader != nil {
		if got := reader.Recent(limit, filter); got != nil {
			events = got
		}
	}
	writeJSON(w, http.StatusOK, auditResponse{Events: events})
}

func (h *Handler) started() time.Time {
	if h == nil {
		return time.Time{}
	}
	return h.StartedAt
}

func (h *Handler) config() *config.Config {
	if h == nil || h.LoadConfig == nil {
		return nil
	}
	return h.LoadConfig()
}

func (h *Handler) reader() audit.Reader {
	if h == nil || h.AuditReader == nil {
		return nil
	}
	return h.AuditReader()
}

func (h *Handler) probe(raw string) (bool, string) {
	if h == nil || h.Probe == nil {
		return false, "tcp dial failed"
	}
	return h.Probe(raw)
}

func routeStatuses(routes []config.Route, probe func(string) (bool, string)) []routeStatus {
	out := make([]routeStatus, 0, len(routes))
	for _, rt := range routes {
		rs := routeStatus{
			ID:         rt.ID,
			Path:       rt.Path,
			Resource:   rt.Resource,
			Extensions: enabledExtensions(rt.Extensions),
		}
		if u, err := url.Parse(rt.Upstream.URL); err == nil {
			rs.Upstream.Origin = u.Scheme + "://" + u.Host
		}
		ok, last := probe(rt.Upstream.URL)
		rs.Upstream.Reachable = ok
		if !ok {
			if last == "" {
				last = "tcp dial failed"
			}
			rs.Upstream.LastError = last
		}
		out = append(out, rs)
	}
	return out
}

func enabledExtensions(ext config.Extensions) []string {
	out := make([]string, 0, 4)
	if ext.Tasks.Enabled {
		out = append(out, "tasks")
	}
	if ext.Skills.Enabled {
		out = append(out, "skills")
	}
	if ext.UI.Enabled {
		out = append(out, "ui")
	}
	if ext.Events.Enabled {
		out = append(out, "events")
	}
	return out
}

func issuerStatuses(auth config.Auth) []issuerStatus {
	out := make([]issuerStatus, 0, len(auth.AuthorizationServers))
	for _, as := range auth.AuthorizationServers {
		out = append(out, issuerStatus{
			Issuer:        as.Issuer,
			JWKSFetchedAt: "",
			KeyIDs:        []string{},
		})
	}
	return out
}

type queryError struct {
	message string
	hint    string
}

func parseAuditQuery(q url.Values) (int, audit.Filter, *queryError) {
	limit := defaultAuditLimit
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, audit.Filter{}, &queryError{
				message: "limit must be a positive integer",
				hint:    "Omit limit for 100, or pass a value from 1 to 1000.",
			}
		}
		if n > maxAuditLimit {
			n = maxAuditLimit
		}
		limit = n
	}
	outcome := strings.TrimSpace(q.Get("outcome"))
	switch audit.Outcome(outcome) {
	case "", audit.OutcomeAllow, audit.OutcomeDeny, audit.OutcomeError:
	default:
		return 0, audit.Filter{}, &queryError{
			message: "outcome must be allow, deny, or error",
			hint:    "Omit outcome to return every recent event.",
		}
	}
	reason := q.Get("reason")
	route := q.Get("route")
	if len(reason) > maxFilterLen || len(route) > maxFilterLen {
		return 0, audit.Filter{}, &queryError{
			message: "reason or route is too long",
			hint:    "Use at most 256 characters.",
		}
	}
	return limit, audit.Filter{
		Outcome: audit.Outcome(outcome),
		Reason:  reason,
		Route:   route,
	}, nil
}

func requireGET(w http.ResponseWriter, r *http.Request) bool {
	if r != nil && r.Method == http.MethodGet {
		return true
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("{\"error\":\"internal_error\",\"message\":\"could not encode the response\"}\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

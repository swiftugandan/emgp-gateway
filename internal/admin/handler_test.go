package admin_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/admin"
	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
)

// fixtureJWT is a compact JWS assembled at init so the source tree never
// contains a JWT-shaped literal. It is not a credential.
var fixtureJWT = compactJWS(`{"alg":"none","typ":"JWT"}`, `{"sub":"admin-api-test"}`, "not-a-signature")

func compactJWS(header, payload, sig string) string {
	enc := func(s string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(s))
	}
	return enc(header) + "." + enc(payload) + "." + enc(sig)
}

const fixtureMarker = "fixture-not-a-secret"

func TestStatusShape(t *testing.T) {
	cfg := &config.Config{
		Auth: config.Auth{
			Mode: "none",
			AuthorizationServers: []config.AuthorizationServer{
				{Issuer: "http://127.0.0.1:8092/as", JWKSURI: "http://127.0.0.1:8092/as/jwks.json"},
				{Issuer: "http://127.0.0.1:8093/as"},
			},
		},
		Servers: []config.Route{
			{
				ID:       "fixture",
				Path:     "/mcp",
				Resource: "http://127.0.0.1:8080/mcp",
				Upstream: config.Upstream{
					URL: "http://user:" + fixtureMarker + "@127.0.0.1:8091/mcp",
					Credential: config.Credential{
						Type:     "static",
						ValueEnv: "EMGP_UPSTREAM_TOKEN",
						Value:    fixtureMarker,
					},
				},
				Extensions: config.Extensions{
					Tasks:  config.ExtensionToggle{Enabled: true},
					Skills: config.ExtensionToggle{Enabled: true},
					UI:     config.ExtensionToggle{Enabled: true},
					Events: config.EventExtension{Enabled: true, Delivery: []string{"poll"}},
				},
			},
			{
				ID:       "down",
				Path:     "/other",
				Resource: "http://127.0.0.1:8081/mcp",
				Upstream: config.Upstream{URL: "http://127.0.0.1:9/mcp"},
			},
		},
	}
	h := &admin.Handler{
		StartedAt:  time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC),
		LoadConfig: func() *config.Config { return cfg },
		Probe: func(raw string) (bool, string) {
			if strings.Contains(raw, "127.0.0.1:9/") {
				return false, ""
			}
			return true, ""
		},
	}
	rr := get(t, h.Status, "/admin/v1/status")
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Content-Type") != "application/json" {
		t.Fatal(rr.Header().Get("Content-Type"))
	}
	if strings.Contains(rr.Body.String(), fixtureMarker) || strings.Contains(rr.Body.String(), "EMGP_UPSTREAM_TOKEN") {
		t.Fatalf("status leaked credential material: %s", rr.Body.String())
	}
	var body struct {
		Version      string    `json:"version"`
		Commit       string    `json:"commit"`
		StartedAt    time.Time `json:"started_at"`
		ConfigDigest string    `json:"config_digest"`
		Routes       []struct {
			ID         string   `json:"id"`
			Path       string   `json:"path"`
			Resource   string   `json:"resource"`
			Extensions []string `json:"extensions"`
			Upstream   struct {
				Origin    string `json:"origin"`
				Reachable bool   `json:"reachable"`
				LastError string `json:"last_error"`
			} `json:"upstream"`
		} `json:"routes"`
		Auth struct {
			Issuers []struct {
				Issuer        string   `json:"issuer"`
				JWKSFetchedAt string   `json:"jwks_fetched_at"`
				KeyIDs        []string `json:"key_ids"`
			} `json:"issuers"`
		} `json:"auth"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Version == "" || body.Commit == "" {
		t.Fatalf("version %q commit %q", body.Version, body.Commit)
	}
	if !body.StartedAt.Equal(h.StartedAt) {
		t.Fatal(body.StartedAt)
	}
	if body.ConfigDigest == "" || body.ConfigDigest != cfg.Digest() {
		t.Fatal(body.ConfigDigest)
	}
	if len(body.Routes) != 2 {
		t.Fatalf("routes %#v", body.Routes)
	}
	up := body.Routes[0]
	if up.ID != "fixture" || up.Path != "/mcp" || up.Resource != "http://127.0.0.1:8080/mcp" {
		t.Fatalf("route %#v", up)
	}
	if up.Upstream.Origin != "http://127.0.0.1:8091" || !up.Upstream.Reachable || up.Upstream.LastError != "" {
		t.Fatalf("upstream %#v", up.Upstream)
	}
	if strings.Join(up.Extensions, ",") != "tasks,skills,ui,events" {
		t.Fatalf("extensions %#v", up.Extensions)
	}
	down := body.Routes[1]
	if down.Upstream.Reachable || down.Upstream.LastError != "tcp dial failed" || len(down.Extensions) != 0 {
		t.Fatalf("down %#v", down)
	}
	if len(body.Auth.Issuers) != 2 {
		t.Fatalf("issuers %#v", body.Auth.Issuers)
	}
	if body.Auth.Issuers[0].Issuer != "http://127.0.0.1:8092/as" || body.Auth.Issuers[0].JWKSFetchedAt != "" || len(body.Auth.Issuers[0].KeyIDs) != 0 {
		t.Fatalf("issuer %#v", body.Auth.Issuers[0])
	}
	if strings.Contains(rr.Body.String(), "jwks.json") {
		t.Fatal("status included jwks_uri")
	}

	post := httptest.NewRecorder()
	h.Status(post, httptest.NewRequest(http.MethodPost, "/admin/v1/status", nil))
	if post.Code != http.StatusMethodNotAllowed || post.Body.Len() != 0 {
		t.Fatalf("post %d %s", post.Code, post.Body.String())
	}
}

func TestStatusNilProbe(t *testing.T) {
	cfg := &config.Config{Servers: []config.Route{{
		ID:       "down",
		Path:     "/mcp",
		Resource: "http://127.0.0.1/mcp",
		Upstream: config.Upstream{URL: "http://127.0.0.1:9/mcp"},
	}}}
	h := &admin.Handler{LoadConfig: func() *config.Config { return cfg }}
	rr := get(t, h.Status, "/admin/v1/status")
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	var body struct {
		Routes []struct {
			Upstream struct {
				Reachable bool   `json:"reachable"`
				LastError string `json:"last_error"`
			} `json:"upstream"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Routes) != 1 || body.Routes[0].Upstream.Reachable || body.Routes[0].Upstream.LastError != "tcp dial failed" {
		t.Fatalf("%s", rr.Body.String())
	}
}

func TestNilHandler(t *testing.T) {
	var h *admin.Handler
	rr := httptest.NewRecorder()
	h.Status(rr, httptest.NewRequest(http.MethodGet, "/admin/v1/status", nil))
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	rr = httptest.NewRecorder()
	h.Audit(rr, httptest.NewRequest(http.MethodGet, "/admin/v1/audit", nil))
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	rr = httptest.NewRecorder()
	h.Conformance(rr, httptest.NewRequest(http.MethodGet, "/admin/v1/conformance", nil))
	assertErr(t, rr, http.StatusNotFound, "not_found")
}

func TestStatusNilConfig(t *testing.T) {
	h := &admin.Handler{StartedAt: time.Unix(0, 0).UTC()}
	rr := get(t, h.Status, "/admin/v1/status")
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	var body struct {
		ConfigDigest string           `json:"config_digest"`
		Routes       []map[string]any `json:"routes"`
		Auth         struct {
			Issuers []map[string]any `json:"issuers"`
		} `json:"auth"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ConfigDigest != "" || len(body.Routes) != 0 || len(body.Auth.Issuers) != 0 {
		t.Fatalf("%s", rr.Body.String())
	}
}

func TestAuditFilterAndLimit(t *testing.T) {
	h := auditHandler(t, []audit.Event{
		{RequestID: "1", Route: "fixture", Outcome: audit.OutcomeAllow},
		{RequestID: "2", Route: "fixture", Outcome: audit.OutcomeDeny, Reason: "insufficient_scope"},
		{RequestID: "3", Route: "other", Outcome: audit.OutcomeDeny, Reason: "bad_audience"},
		{RequestID: "4", Route: "other", Outcome: audit.OutcomeError, Reason: "upstream_unreachable"},
	})

	one := auditIDs(t, get(t, h.Audit, "/admin/v1/audit?limit=1"))
	if strings.Join(one, ",") != "4" {
		t.Fatalf("newest %v", one)
	}
	denies := auditIDs(t, get(t, h.Audit, "/admin/v1/audit?outcome=deny"))
	if strings.Join(denies, ",") != "3,2" {
		t.Fatalf("deny %v", denies)
	}
	reason := auditIDs(t, get(t, h.Audit, "/admin/v1/audit?reason=insufficient_scope"))
	if strings.Join(reason, ",") != "2" {
		t.Fatalf("reason %v", reason)
	}
	route := auditIDs(t, get(t, h.Audit, "/admin/v1/audit?route=other&outcome=deny"))
	if strings.Join(route, ",") != "3" {
		t.Fatalf("route %v", route)
	}
	empty := auditIDs(t, get(t, h.Audit, "/admin/v1/audit?outcome=allow&reason=insufficient_scope"))
	if len(empty) != 0 {
		t.Fatalf("empty %v", empty)
	}

	many := make([]audit.Event, 101)
	for i := range many {
		many[i] = audit.Event{RequestID: strconv.Itoa(i + 1), Route: "fixture", Outcome: audit.OutcomeAllow}
	}
	def := auditIDs(t, get(t, auditHandler(t, many).Audit, "/admin/v1/audit"))
	if len(def) != 100 || def[0] != "101" {
		t.Fatalf("default limit %d first %v", len(def), def)
	}

	cappedSrc := make([]audit.Event, 1001)
	for i := range cappedSrc {
		cappedSrc[i] = audit.Event{RequestID: strconv.Itoa(i + 1), Route: "fixture", Outcome: audit.OutcomeDeny, Reason: "insufficient_scope"}
	}
	capped := auditIDs(t, get(t, auditHandler(t, cappedSrc).Audit, "/admin/v1/audit?limit=5000&outcome=deny&reason=insufficient_scope&route=fixture"))
	if len(capped) != 1000 || capped[0] != "1001" || capped[len(capped)-1] != "2" {
		t.Fatalf("cap len %d first %s last %s", len(capped), firstID(capped), lastID(capped))
	}
}

func TestAuditInvalidQuery(t *testing.T) {
	h := auditHandler(t, nil)
	cases := []string{
		"/admin/v1/audit?limit=0",
		"/admin/v1/audit?limit=-3",
		"/admin/v1/audit?limit=nope",
		"/admin/v1/audit?outcome=nope",
		"/admin/v1/audit?reason=" + strings.Repeat("r", 257),
		"/admin/v1/audit?route=" + strings.Repeat("r", 257),
	}
	for _, target := range cases {
		rr := get(t, h.Audit, target)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s -> %d %s", target, rr.Code, rr.Body.String())
		}
		var body struct {
			Error   string `json:"error"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Error != "invalid_query" || body.Message == "" || body.Hint == "" {
			t.Fatalf("%s %#v", target, body)
		}
	}
	post := httptest.NewRecorder()
	h.Audit(post, httptest.NewRequest(http.MethodPost, "/admin/v1/audit", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatal(post.Code)
	}
}

func TestAuditNilReader(t *testing.T) {
	h := &admin.Handler{}
	rr := get(t, h.Audit, "/admin/v1/audit")
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Code)
	}
	var body struct {
		Events []audit.Event `json:"events"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Events) != 0 {
		t.Fatalf("%s", rr.Body.String())
	}
}

func TestConformanceMissingAndFound(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	raw := `{
  "schema_version": "1",
  "outcome": "selected-tests-passed",
  "counts": {"pass": 2, "fail": 0, "error": 0, "skip": 1},
  "tests": [{"id": "CORE-02", "status": "PASS", "message": "a<b>"}]
}`
	if err := os.WriteFile(reportPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	unset := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{}
	}}
	rr := get(t, unset.Conformance, "/admin/v1/conformance")
	assertErr(t, rr, http.StatusNotFound, "not_found")
	if !strings.Contains(rr.Body.String(), "admin.conformance_report_path") {
		t.Fatal(rr.Body.String())
	}

	missingPath := filepath.Join(dir, "missing.json")
	missing := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: missingPath}}
	}}
	rr = get(t, missing.Conformance, "/admin/v1/conformance?path="+reportPath)
	assertErr(t, rr, http.StatusNotFound, "not_found")
	if strings.Contains(rr.Body.String(), missingPath) || strings.Contains(rr.Body.String(), reportPath) {
		t.Fatalf("404 leaked a path: %s", rr.Body.String())
	}

	dirH := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: dir}}
	}}
	rr = get(t, dirH.Conformance, "/admin/v1/conformance")
	assertErr(t, rr, http.StatusNotFound, "not_found")
	if strings.Contains(rr.Body.String(), dir) {
		t.Fatal(rr.Body.String())
	}

	okH := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: reportPath}}
	}}
	rr = get(t, okH.Conformance, "/admin/v1/conformance?path=/tmp/ignored")
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Outcome string `json:"outcome"`
		Counts  struct {
			Pass int `json:"pass"`
			Skip int `json:"skip"`
		} `json:"counts"`
		Tests []struct {
			ID      string `json:"id"`
			Message string `json:"message"`
		} `json:"tests"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Outcome != "selected-tests-passed" || body.Counts.Pass != 2 || body.Counts.Skip != 1 {
		t.Fatalf("%s", rr.Body.String())
	}
	if len(body.Tests) != 1 || body.Tests[0].ID != "CORE-02" || body.Tests[0].Message != "a<b>" {
		t.Fatalf("%s", rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), reportPath) {
		t.Fatal("response included the report path")
	}

	post := httptest.NewRecorder()
	okH.Conformance(post, httptest.NewRequest(http.MethodPost, "/admin/v1/conformance", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatal(post.Code)
	}
}

func TestConformanceRedactsAndRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "secret-report.json")
	payload := map[string]any{
		"outcome":       "selected-tests-passed",
		"note":          "saw " + fixtureJWT + " and Bearer " + fixtureMarker,
		"authorization": "Bearer " + fixtureMarker,
		"access_token":  fixtureMarker,
		"nested":        []any{map[string]any{"token": fixtureMarker, "message": fixtureJWT}},
		"counts":        map[string]any{"pass": 1},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	h := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: secretPath}}
	}}
	rr := get(t, h.Conformance, "/admin/v1/conformance")
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	text := rr.Body.String()
	if strings.Contains(text, fixtureJWT) || strings.Contains(text, fixtureMarker) || strings.Contains(text, "eyJ") {
		t.Fatalf("report leaked token material: %s", text)
	}
	var body struct {
		Outcome string `json:"outcome"`
		Counts  struct {
			Pass int `json:"pass"`
		} `json:"counts"`
		Authorization string `json:"authorization"`
		AccessToken   string `json:"access_token"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Outcome != "selected-tests-passed" || body.Counts.Pass != 1 {
		t.Fatalf("%s", text)
	}
	if body.Authorization != "" || body.AccessToken != "" {
		t.Fatalf("secret fields kept values: %s", text)
	}

	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte("not-json "+fixtureMarker+" "+fixtureJWT), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: badPath}}
	}}
	rr = get(t, bad.Conformance, "/admin/v1/conformance")
	assertErr(t, rr, http.StatusInternalServerError, "invalid_report")
	if strings.Contains(rr.Body.String(), fixtureMarker) || strings.Contains(rr.Body.String(), fixtureJWT) || strings.Contains(rr.Body.String(), badPath) {
		t.Fatalf("invalid report echoed input: %s", rr.Body.String())
	}

	trailPath := filepath.Join(dir, "trail.json")
	if err := os.WriteFile(trailPath, []byte(`{"ok":true}{"ok":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	trail := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: trailPath}}
	}}
	rr = get(t, trail.Conformance, "/admin/v1/conformance")
	assertErr(t, rr, http.StatusInternalServerError, "invalid_report")

	bigPath := filepath.Join(dir, "big.json")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(4<<20 + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	big := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: bigPath}}
	}}
	rr = get(t, big.Conformance, "/admin/v1/conformance")
	assertErr(t, rr, http.StatusRequestEntityTooLarge, "too_large")
	if strings.Contains(rr.Body.String(), bigPath) {
		t.Fatal(rr.Body.String())
	}

	blocked := filepath.Join(dir, "blocked.json")
	if err := os.WriteFile(blocked, []byte(`{"token":"`+fixtureMarker+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o600) })
	blockedH := &admin.Handler{LoadConfig: func() *config.Config {
		return &config.Config{Admin: config.Admin{ConformanceReportPath: blocked}}
	}}
	rr = get(t, blockedH.Conformance, "/admin/v1/conformance")
	assertErr(t, rr, http.StatusInternalServerError, "read_failed")
	if strings.Contains(rr.Body.String(), blocked) || strings.Contains(rr.Body.String(), fixtureMarker) {
		t.Fatalf("read error leaked path or file: %s", rr.Body.String())
	}
}

func auditHandler(t *testing.T, events []audit.Event) *admin.Handler {
	t.Helper()
	var buf bytes.Buffer
	sink, err := audit.New(config.Audit{Sink: "stdout", OnFailure: "fail_closed"}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	for _, ev := range events {
		ev.Time = time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
		ev.GatewayVersion = "dev"
		if err := sink.Write(context.Background(), ev); err != nil {
			t.Fatal(err)
		}
	}
	reader, ok := sink.(audit.Reader)
	if !ok {
		t.Fatal("sink is not a reader")
	}
	return &admin.Handler{AuditReader: func() audit.Reader { return reader }}
}

func get(t *testing.T, h http.HandlerFunc, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rr := httptest.NewRecorder()
	h(rr, req)
	return rr
}

func auditIDs(t *testing.T, rr *httptest.ResponseRecorder) []string {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Events []struct {
			RequestID string `json:"request_id"`
		} `json:"events"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(body.Events))
	for _, ev := range body.Events {
		ids = append(ids, ev.RequestID)
	}
	return ids
}

func assertErr(t *testing.T, rr *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rr.Code != status {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error != code || body.Message == "" || body.Hint == "" {
		t.Fatalf("%#v", body)
	}
}

func firstID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func lastID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

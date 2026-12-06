package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/version"
)

const (
	adminHTTPTimeout = 800 * time.Millisecond
	tcpCheckTimeout  = 400 * time.Millisecond
)

type statusView struct {
	Live         bool
	Version      string
	Commit       string
	StartedAt    string
	ConfigDigest string
	Listen       string
	Admin        string
	AdminURL     string
	Routes       []statusRouteView
	Issuers      []statusIssuerView
}

type statusRouteView struct {
	ID         string
	Path       string
	Resource   string
	Upstream   string
	Origin     string
	Reachable  *bool
	LastError  string
	Extensions []string
}

type statusIssuerView struct {
	Issuer        string
	JWKSFetchedAt string
	KeyIDs        []string
}

type liveStatus struct {
	Version      string `json:"version"`
	Commit       string `json:"commit"`
	StartedAt    string `json:"started_at"`
	ConfigDigest string `json:"config_digest"`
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

type statusJSON struct {
	Live         bool              `json:"live"`
	Source       string            `json:"source"`
	Version      string            `json:"version"`
	Commit       string            `json:"commit"`
	StartedAt    string            `json:"started_at,omitempty"`
	ConfigDigest string            `json:"config_digest"`
	Listen       string            `json:"listen"`
	Admin        string            `json:"admin"`
	Routes       []statusJSONRoute `json:"routes"`
	Auth         *statusJSONAuth   `json:"auth,omitempty"`
}

type statusJSONRoute struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Resource   string   `json:"resource"`
	Upstream   string   `json:"upstream,omitempty"`
	Origin     string   `json:"origin,omitempty"`
	Reachable  *bool    `json:"reachable,omitempty"`
	LastError  string   `json:"last_error,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
}

type statusJSONAuth struct {
	Issuers []statusJSONIssuer `json:"issuers"`
}

type statusJSONIssuer struct {
	Issuer        string   `json:"issuer"`
	JWKSFetchedAt string   `json:"jwks_fetched_at,omitempty"`
	KeyIDs        []string `json:"key_ids,omitempty"`
}

func cmdStatus(args []string) int {
	jsonOut := false
	filtered := args[:0]
	for _, a := range args {
		if a == "--json" {
			jsonOut = true
			continue
		}
		filtered = append(filtered, a)
	}
	path, rest, err := configPath(filtered)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if len(rest) == 1 && rest[0] == "-h" {
		fmt.Println(`Usage: emgp-gateway status -c FILE [--json]
Print listen addresses, routes and the config digest as a table.
Colour is used only when stdout is a TTY, and never with --json.
When a gateway is reachable on admin.addr, values come from
GET /admin/v1/status. Otherwise the table is the config file
and is marked not live. JWKS fetch times are shown only when
the admin API reports them; they are never invented.

Example: emgp-gateway status -c gateway.json`)
		return 0
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "status needs -c FILE")
		return 2
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	view := viewFromConfig(cfg)
	if live, ok := fetchLiveStatus(cfg); ok {
		applyLive(&view, live)
	}
	if jsonOut {
		return writeStatusJSON(os.Stdout, view)
	}
	writeStatusTable(os.Stdout, writerColor(os.Stdout), view)
	return 0
}

func viewFromConfig(cfg *config.Config) statusView {
	v := statusView{
		Live:         false,
		Version:      version.Version,
		Commit:       version.Commit,
		ConfigDigest: cfg.Digest(),
		Listen:       cfg.Listen.Addr,
		Admin:        cfg.Admin.Addr,
		AdminURL:     adminURL(cfg, "/admin/v1/status"),
		Routes:       make([]statusRouteView, 0, len(cfg.Servers)),
		Issuers:      make([]statusIssuerView, 0, len(cfg.Auth.AuthorizationServers)),
	}
	for _, r := range cfg.Servers {
		v.Routes = append(v.Routes, statusRouteView{
			ID:       r.ID,
			Path:     r.Path,
			Resource: r.Resource,
			Upstream: r.Upstream.URL,
		})
	}
	for _, as := range cfg.Auth.AuthorizationServers {
		v.Issuers = append(v.Issuers, statusIssuerView{Issuer: as.Issuer})
	}
	return v
}

func applyLive(v *statusView, live liveStatus) {
	v.Live = true
	if live.Version != "" {
		v.Version = live.Version
	}
	if live.Commit != "" {
		v.Commit = live.Commit
	}
	v.StartedAt = live.StartedAt
	if live.ConfigDigest != "" {
		v.ConfigDigest = live.ConfigDigest
	}
	if live.Routes != nil {
		routes := make([]statusRouteView, 0, len(live.Routes))
		byID := make(map[string]statusRouteView, len(v.Routes))
		for _, r := range v.Routes {
			byID[r.ID] = r
		}
		for _, r := range live.Routes {
			reach := r.Upstream.Reachable
			item := statusRouteView{
				ID:         r.ID,
				Path:       r.Path,
				Resource:   r.Resource,
				Origin:     r.Upstream.Origin,
				Reachable:  &reach,
				LastError:  r.Upstream.LastError,
				Extensions: r.Extensions,
			}
			if prev, ok := byID[r.ID]; ok {
				item.Upstream = prev.Upstream
			}
			routes = append(routes, item)
		}
		v.Routes = routes
	}
	if live.Auth.Issuers != nil {
		issuers := make([]statusIssuerView, 0, len(live.Auth.Issuers))
		for _, is := range live.Auth.Issuers {
			issuers = append(issuers, statusIssuerView{
				Issuer:        is.Issuer,
				JWKSFetchedAt: is.JWKSFetchedAt,
				KeyIDs:        is.KeyIDs,
			})
		}
		v.Issuers = issuers
	}
}

func fetchLiveStatus(cfg *config.Config) (liveStatus, bool) {
	var zero liveStatus
	ctx, cancel := context.WithTimeout(context.Background(), adminHTTPTimeout)
	defer cancel()
	resp, err := adminGET(ctx, cfg, "/admin/v1/status")
	if err != nil {
		return zero, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, false
	}
	var live liveStatus
	if err := json.NewDecoder(resp.Body).Decode(&live); err != nil {
		return zero, false
	}
	return live, true
}

func adminURL(cfg *config.Config, path string) string {
	scheme := "http"
	if cfg.Admin.TLSCertFile != "" {
		scheme = "https"
	}
	return scheme + "://" + cfg.Admin.Addr + path
}

func checkedAdminURL(cfg *config.Config, path string) (string, error) {
	if path == "" || !strings.HasPrefix(path, "/") {
		return "", fmt.Errorf("admin path %q is invalid", path)
	}
	u, err := url.Parse(adminURL(cfg, path))
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("unsupported admin URL scheme")
	}
	if u.Host == "" || u.User != nil {
		return "", fmt.Errorf("admin URL host is invalid")
	}
	if u.Scheme == "http" && !addrLoopback(u.Host) {
		return "", fmt.Errorf("http admin is only allowed on loopback")
	}
	return u.String(), nil
}

func adminGET(ctx context.Context, cfg *config.Config, path string) (*http.Response, error) {
	raw, err := checkedAdminURL(cfg, path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil) //nolint:gosec // G704: admin.addr is operator configuration, not request input.
	if err != nil {
		return nil, err
	}
	if tok := adminBearer(cfg); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	return adminHTTPClient().Do(req) //nolint:gosec // G704: admin.addr is operator configuration, not request input.
}

func adminBearer(cfg *config.Config) string {
	if cfg.Admin.TokenEnv == "" {
		return ""
	}
	return os.Getenv(cfg.Admin.TokenEnv)
}

func adminHTTPClient() *http.Client {
	return &http.Client{Timeout: adminHTTPTimeout}
}

func writeStatusJSON(w io.Writer, v statusView) int {
	out := statusJSON{
		Live:         v.Live,
		Source:       statusSource(v),
		Version:      v.Version,
		Commit:       v.Commit,
		StartedAt:    v.StartedAt,
		ConfigDigest: v.ConfigDigest,
		Listen:       v.Listen,
		Admin:        v.Admin,
		Routes:       make([]statusJSONRoute, 0, len(v.Routes)),
	}
	for _, r := range v.Routes {
		out.Routes = append(out.Routes, statusJSONRoute(r))
	}
	if len(v.Issuers) > 0 {
		auth := &statusJSONAuth{Issuers: make([]statusJSONIssuer, 0, len(v.Issuers))}
		for _, is := range v.Issuers {
			auth.Issuers = append(auth.Issuers, statusJSONIssuer(is))
		}
		out.Auth = auth
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func statusSource(v statusView) string {
	if v.Live {
		return "admin"
	}
	return "config"
}

func writeStatusTable(w io.Writer, color bool, v statusView) {
	source := "config, not live"
	if v.Live {
		source = "live"
	}
	fmt.Fprintf(w, "%s  %s  (%s)\n", paint(color, ansiBold, "emgp-gateway"), v.Version, source)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "%s\t%s\n", paint(color, ansiCyan, "FIELD"), paint(color, ansiCyan, "VALUE"))
	fmt.Fprintf(tw, "version\t%s\n", v.Version)
	fmt.Fprintf(tw, "commit\t%s\n", v.Commit)
	if v.StartedAt != "" {
		fmt.Fprintf(tw, "started_at\t%s\n", v.StartedAt)
	}
	fmt.Fprintf(tw, "config_digest\t%s\n", v.ConfigDigest)
	fmt.Fprintf(tw, "listen\t%s\n", v.Listen)
	fmt.Fprintf(tw, "admin\t%s\n", v.Admin)
	fmt.Fprintf(tw, "source\t%s\n", statusSource(v))
	_ = tw.Flush()
	if !v.Live {
		fmt.Fprintf(w, "hint: no gateway is reachable at %s; showing the config file\n", v.AdminURL)
	}
	fmt.Fprintln(w)
	rw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if v.Live {
		fmt.Fprintf(rw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			paint(color, ansiCyan, "ROUTE"),
			paint(color, ansiCyan, "PATH"),
			paint(color, ansiCyan, "RESOURCE"),
			paint(color, ansiCyan, "ORIGIN"),
			paint(color, ansiCyan, "REACHABLE"),
			paint(color, ansiCyan, "EXTENSIONS"),
		)
		for _, r := range v.Routes {
			fmt.Fprintf(rw, "%s\t%s\t%s\t%s\t%s\t%s\n",
				r.ID, r.Path, r.Resource, r.Origin, reachableCell(color, r), joinExt(r.Extensions))
		}
	} else {
		fmt.Fprintf(rw, "%s\t%s\t%s\t%s\n",
			paint(color, ansiCyan, "ROUTE"),
			paint(color, ansiCyan, "PATH"),
			paint(color, ansiCyan, "RESOURCE"),
			paint(color, ansiCyan, "UPSTREAM"),
		)
		for _, r := range v.Routes {
			fmt.Fprintf(rw, "%s\t%s\t%s\t%s\n", r.ID, r.Path, r.Resource, r.Upstream)
		}
	}
	_ = rw.Flush()
	if len(v.Issuers) == 0 {
		return
	}
	fmt.Fprintln(w)
	iw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintf(iw, "%s\t%s\n", paint(color, ansiCyan, "ISSUER"), paint(color, ansiCyan, "JWKS"))
	for _, is := range v.Issuers {
		fmt.Fprintf(iw, "%s\t%s\n", is.Issuer, jwksCell(is))
	}
	_ = iw.Flush()
}

func reachableCell(color bool, r statusRouteView) string {
	if r.Reachable == nil {
		return "—"
	}
	if *r.Reachable {
		return paint(color, ansiGreen, "yes")
	}
	msg := "no"
	if r.LastError != "" {
		msg = "no (" + r.LastError + ")"
	}
	return paint(color, ansiRed, msg)
}

func joinExt(ext []string) string {
	if len(ext) == 0 {
		return ""
	}
	return strings.Join(ext, ",")
}

func jwksCell(is statusIssuerView) string {
	if is.JWKSFetchedAt != "" {
		return is.JWKSFetchedAt
	}
	return "(not fetched)"
}

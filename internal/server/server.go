package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/version"
)

// Gateway is the wired request handler. cmd constructs it via internal/app
// so this package does not import app (cmd → app → server).
type Gateway interface {
	Handler() http.Handler
	Close() error
	MetricsHandler() http.Handler
	// AuditReader is the in-memory ring, or nil when the sink does not
	// implement audit.Reader. The admin API calls it per request.
	AuditReader() audit.Reader
}

// BuildFunc rebuilds a Gateway after a config reload.
type BuildFunc func(*config.Config) (Gateway, error)

type Options struct {
	ConfigPath string
	Logger     *slog.Logger
	Build      BuildFunc
}

type Server struct {
	cfgPath string
	snap    *config.Snapshot
	gw      atomic.Pointer[Gateway]
	build   BuildFunc
	logger  *slog.Logger
	ready   atomic.Bool
	public  *http.Server
	admin   *http.Server
	started time.Time
}

func New(cfg *config.Config, gw Gateway, opts Options) (*Server, error) {
	if gw == nil {
		return nil, fmt.Errorf("server: nil gateway")
	}
	logger := opts.Logger
	if logger == nil {
		logger = telemetry.NewLogger(cfg.Log)
	}
	s := &Server{
		cfgPath: opts.ConfigPath,
		snap:    config.NewSnapshot(cfg),
		build:   opts.Build,
		logger:  logger,
		started: time.Now().UTC(),
	}
	s.gw.Store(&gw)
	s.ready.Store(true)

	s.public = &http.Server{
		Addr:              cfg.Listen.Addr,
		Handler:           s.publicMux(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	s.admin = &http.Server{
		Addr:              cfg.Admin.Addr,
		Handler:           s.adminMux(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := maybeTLS(s.admin, cfg.Admin); err != nil {
		return nil, err
	}
	return s, nil
}

func maybeTLS(srv *http.Server, admin config.Admin) error {
	if admin.TLSCertFile == "" && admin.TLSKeyFile == "" {
		return nil
	}
	cert, err := tls.LoadX509KeyPair(admin.TLSCertFile, admin.TLSKeyFile)
	if err != nil {
		return fmt.Errorf("admin tls: %w", err)
	}
	srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	return nil
}

func (s *Server) PublicHandler() http.Handler { return s.publicMux() }

func (s *Server) AdminHandler() http.Handler { return s.adminMux() }

func (s *Server) ServePublic(_ context.Context, ln net.Listener) error {
	return s.public.Serve(ln)
}

func (s *Server) publicMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/readyz", s.handleReady)
	mux.HandleFunc("/", s.handlePublic)
	return mux
}

func (s *Server) adminMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/readyz", s.handleReady)
	mux.HandleFunc("/admin/v1/status", s.handleStatus)
	mux.HandleFunc("/admin/v1/reload", s.handleReload)
	if p := s.gw.Load(); p != nil && *p != nil && (*p).MetricsHandler() != nil {
		mux.Handle("/metrics", (*p).MetricsHandler())
	}
	return withAdminGuard(mux, s.snap)
}

func (s *Server) handlePublic(w http.ResponseWriter, r *http.Request) {
	p := s.gw.Load()
	if p == nil || *p == nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	(*p).Handler().ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) handleReady(w http.ResponseWriter, _ *http.Request) {
	if !s.ready.Load() {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	cfg := s.snap.Load()
	if cfg == nil {
		http.Error(w, "no config", http.StatusServiceUnavailable)
		return
	}
	for _, route := range cfg.Servers {
		if err := tcpReachable(route.Upstream.URL, 2*time.Second); err != nil {
			http.Error(w, "upstream tcp not reachable", http.StatusServiceUnavailable)
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ready\n"))
}

func tcpReachable(raw string, timeout time.Duration) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	c, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return err
	}
	return c.Close()
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	cfg := s.snap.Load()
	type routeStatus struct {
		ID       string `json:"id"`
		Path     string `json:"path"`
		Resource string `json:"resource"`
		Upstream struct {
			Origin    string `json:"origin"`
			Reachable bool   `json:"reachable"`
			LastError string `json:"last_error,omitempty"`
		} `json:"upstream"`
	}
	out := map[string]any{
		"version":       version.Version,
		"commit":        version.Commit,
		"started_at":    s.started,
		"config_digest": "",
		"routes":        []routeStatus{},
	}
	if cfg != nil {
		out["config_digest"] = cfg.Digest()
		routes := make([]routeStatus, 0, len(cfg.Servers))
		for _, rt := range cfg.Servers {
			rs := routeStatus{ID: rt.ID, Path: rt.Path, Resource: rt.Resource}
			if u, err := url.Parse(rt.Upstream.URL); err == nil {
				rs.Upstream.Origin = u.Scheme + "://" + u.Host
			}
			if err := tcpReachable(rt.Upstream.URL, 500*time.Millisecond); err != nil {
				rs.Upstream.LastError = "tcp dial failed"
			} else {
				rs.Upstream.Reachable = true
			}
			routes = append(routes, rs)
		}
		out["routes"] = routes
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := s.Reload(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *Server) Reload() error {
	if s.cfgPath == "" {
		return fmt.Errorf("no config path to reload")
	}
	cfg, err := s.snap.Reload(s.cfgPath)
	if err != nil {
		return err
	}
	if s.build == nil {
		return fmt.Errorf("no gateway builder for reload")
	}
	next, err := s.build(cfg)
	if err != nil {
		return err
	}
	old := s.gw.Swap(&next)
	if old != nil && *old != nil {
		_ = (*old).Close()
	}
	s.logger.Info("config reloaded", "digest", cfg.Digest())
	return nil
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 2)
	go func() {
		s.logger.Info("public listen", "addr", s.public.Addr)
		if err := s.public.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	go func() {
		s.logger.Info("admin listen", "addr", s.admin.Addr)
		var err error
		if s.admin.TLSConfig != nil {
			err = s.admin.ListenAndServeTLS("", "")
		} else {
			err = s.admin.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sigCh)

	for {
		select {
		case <-ctx.Done():
			shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			return s.Shutdown(shutCtx)
		case err := <-errCh:
			return err
		case sig := <-sigCh:
			switch sig {
			case syscall.SIGHUP:
				if err := s.Reload(); err != nil {
					s.logger.Error("reload failed", "err", err)
				}
			default:
				cfg := s.snap.Load()
				grace := 20 * time.Second
				if cfg != nil && cfg.Limits.ShutdownGrace > 0 {
					grace = cfg.Limits.ShutdownGrace.Duration()
				}
				shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), grace)
				defer cancel()
				return s.Shutdown(shutCtx)
			}
		}
	}
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.ready.Store(false)
	s.logger.Info("shutting down")
	err1 := s.public.Shutdown(ctx)
	err2 := s.admin.Shutdown(ctx)
	if p := s.gw.Load(); p != nil && *p != nil {
		_ = (*p).Close()
	}
	if err1 != nil {
		return err1
	}
	return err2
}

func withAdminGuard(next http.Handler, snap *config.Snapshot) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := snap.Load()
		if cfg == nil {
			next.ServeHTTP(w, r)
			return
		}
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if isLoopback(host) {
			next.ServeHTTP(w, r)
			return
		}
		if cfg.Admin.TokenEnv == "" || cfg.Admin.TLSCertFile == "" {
			http.Error(w, "admin is loopback-only unless token_env and TLS are set", http.StatusForbidden)
			return
		}
		want := os.Getenv(cfg.Admin.TokenEnv)
		got := r.Header.Get("Authorization")
		if want == "" || got != "Bearer "+want {
			w.Header().Set("WWW-Authenticate", `Bearer realm="admin"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopback(host string) bool {
	h := host
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

package app

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/audit"
	"github.com/swiftugandan/emgp-gateway/internal/authz"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/ext/events"
	"github.com/swiftugandan/emgp-gateway/internal/ext/skills"
	"github.com/swiftugandan/emgp-gateway/internal/ext/tasks"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
	"github.com/swiftugandan/emgp-gateway/internal/identity/resourcemeta"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/protocol"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/upstreamcred"
	"github.com/swiftugandan/emgp-gateway/internal/version"
)

// App is the wired gateway. Workstreams replace constructor bodies inside
// their own packages. A change to this file needs a contract-change PR.
type App struct {
	Config       *config.Config
	Logger       *slog.Logger
	Metrics      telemetry.Metrics
	Tracer       telemetry.Tracer
	Audit        audit.Sink
	Chains       map[string]*pipeline.Chain // keyed by route path
	Routes       []config.Route
	Metadata     identity.MetadataHandler
	TaskStore    tasks.Store
	CursorSealer events.Sealer
	closers      []io.Closer
}

// New builds the pipeline from cfg by calling every workstream constructor.
func New(cfg *config.Config) (*App, error) {
	return NewWithSink(cfg, nil)
}

// NewWithSink is New with an explicit audit writer (tests).
func NewWithSink(cfg *config.Config, auditWriter io.Writer) (*App, error) {
	if cfg == nil {
		return nil, fmt.Errorf("app: nil config")
	}
	logger := telemetry.NewLogger(cfg.Log)
	metrics, tracer := telemetry.New(cfg.Telemetry)
	sink, err := audit.New(cfg.Audit, auditWriter)
	if err != nil {
		return nil, err
	}
	closeOnErr := true
	defer func() {
		if closeOnErr {
			_ = sink.Close()
		}
	}()

	authenticator := jwt.NewAuthenticator(cfg.Auth)
	authorizer := authz.NewScopeAuthorizer(*cfg)
	meta := resourcemeta.NewHandler(cfg.Servers, cfg.Auth)

	taskStore := tasks.NewMemoryStore(0, time.Now)
	taskGuard := tasks.NewGuard(taskStore)
	taskRecorder := tasks.NewRecorder(taskStore, cfg.State.Tasks.MaxTTL.Duration())

	ring, err := events.ParseKeyRing("")
	if err != nil {
		return nil, err
	}
	sealer := events.NewHMACSealer(ring, cfg.State.Events.CursorTTL.Duration(), time.Now)
	eventOpen := events.NewOpenStage(sealer)
	eventSeal := events.NewSealHook(sealer)
	uriGuard := skills.NewURIGuard()
	transport := protocol.NewTransportStage(cfg.Protocol)

	digest := ""
	a := &App{
		Config:       cfg,
		Logger:       logger,
		Metrics:      metrics,
		Tracer:       tracer,
		Audit:        sink,
		Chains:       make(map[string]*pipeline.Chain, len(cfg.Servers)),
		Routes:       cfg.Servers,
		Metadata:     meta,
		TaskStore:    taskStore,
		CursorSealer: sealer,
		closers:      []io.Closer{sink, taskStore},
	}

	maxBytes := cfg.Limits.MaxRequestBytes
	for i := range cfg.Servers {
		route := cfg.Servers[i]
		cred, err := upstreamcred.New(route.Upstream.Credential)
		if err != nil {
			return nil, fmt.Errorf("app: route %q credential: %w", route.ID, err)
		}
		fwd, err := proxy.NewForwarder(&route, cred, proxy.ForwarderOptions{
			Timeout:          cfg.Limits.UpstreamTimeout,
			MaxResponseBytes: cfg.Limits.MaxResponseBytes,
		})
		if err != nil {
			return nil, fmt.Errorf("app: route %q forwarder: %w", route.ID, err)
		}
		discover := protocol.NewDiscoverFilter(&route)
		chain, err := pipeline.NewChain(pipeline.ChainOptions{
			Stages: []pipeline.Stage{
				pipeline.AuthenticateStage{Auth: authenticator},
				transport,
				pipeline.AuthorizeStage{Authz: authorizer},
				taskGuard,
				eventOpen,
				uriGuard,
			},
			Hooks: []pipeline.ResponseHook{
				discover,
				taskRecorder,
				eventSeal,
			},
			Forwarder:      fwd,
			Audit:          sink,
			Metrics:        metrics,
			Tracer:         tracer,
			Logger:         logger,
			ConfigDigest:   digest,
			GatewayVersion: version.Version,
			MaxRequestBytes: func(*config.Route) int64 {
				if maxBytes > 0 {
					return maxBytes
				}
				return 1 << 20
			},
		})
		if err != nil {
			return nil, err
		}
		path := route.Path
		if path == "" {
			path = "/mcp"
		}
		a.Chains[path] = chain
	}
	closeOnErr = false
	return a, nil
}

func (a *App) Close() error {
	var first error
	for _, c := range a.closers {
		if c == nil {
			continue
		}
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// MetricsHandler is the Prometheus-text endpoint (no-op in F0).
func (a *App) MetricsHandler() http.Handler {
	if a == nil || a.Metrics == nil {
		return http.NotFoundHandler()
	}
	return a.Metrics.Handler()
}

// Handler returns the public MCP mux (path -> chain). The server package
// mounts health, readiness and well-known routes around this.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	for path, chain := range a.Chains {
		p, ch := path, chain
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			var route *config.Route
			for i := range a.Routes {
				if a.Routes[i].Path == p || (a.Routes[i].Path == "" && p == "/mcp") {
					route = &a.Routes[i]
					break
				}
			}
			r = r.WithContext(pipeline.WithRoute(r.Context(), route))
			ch.ServeHTTP(w, r)
		})
	}
	if a.Metadata != nil {
		mux.Handle("/.well-known/oauth-protected-resource/", a.Metadata)
		mux.Handle("/.well-known/oauth-protected-resource", a.Metadata)
	}
	return mux
}

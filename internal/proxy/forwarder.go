package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
)

type ForwarderOptions struct {
	Timeout          config.Duration
	MaxResponseBytes int64
	Transport        *http.Transport
}

type httpForwarder struct {
	route   *config.Route
	cred    CredentialSource
	client  *http.Client
	maxResp int64
	timeout time.Duration
}

func NewForwarder(route *config.Route, cred CredentialSource, opts ForwarderOptions) (pipeline.Forwarder, error) {
	if route == nil || route.Upstream.URL == "" {
		return nil, fmt.Errorf("proxy: route upstream URL is required")
	}
	if cred == nil {
		cred = NewNone()
	}
	timeout := opts.Timeout.Duration()
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxResp := opts.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = 8 << 20
	}
	tr := opts.Transport
	if tr == nil {
		tr = &http.Transport{
			Proxy:                 nil,
			MaxIdleConnsPerHost:   32,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: timeout,
			ForceAttemptHTTP2:     true,
		}
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &httpForwarder{
		route:   route,
		cred:    cred,
		client:  client,
		maxResp: maxResp,
		timeout: timeout,
	}, nil
}

func (f *httpForwarder) Forward(ctx context.Context, ex *pipeline.Exchange, buffer bool) (*mcp.Response, error) {
	if ex == nil || ex.Req == nil {
		return nil, gwerr.Internal(fmt.Errorf("proxy: missing request"))
	}
	body, err := ex.Req.Bytes()
	if err != nil {
		return nil, gwerr.Internal(err)
	}
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.route.Upstream.URL, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, gwerr.UpstreamUnavailable(err)
	}
	if ex.HTTP != nil {
		copyForwardHeaders(ex.HTTP.Header, req.Header)
	}
	stripRequestHeaders(req)
	applyParamHeaders(req.Header, ex.Req)
	telemetry.InjectHTTP(ctx, req.Header)
	setTransportHeaders(req.Header, ex.Transport.Method, ex.Transport.Name, ex.Transport.ProtocolVersion,
		ex.Transport.HasMethod, ex.Transport.HasName, ex.Transport.HasProtocolVersion)
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := f.cred.Apply(ctx, req, ex.Principal); err != nil {
		cancel()
		return nil, gwerr.Internal(err)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		cancel()
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			return nil, gwerr.UpstreamTimeout(err)
		}
		return nil, gwerr.UpstreamUnavailable(err)
	}
	ex.UpstreamCalled = true

	out := &mcp.Response{
		HTTPStatus:  resp.StatusCode,
		Header:      filterResponseHeaders(resp.Header),
		ContentType: resp.Header.Get("Content-Type"),
	}

	// Event streams must not be withheld for response hooks. Task recording
	// wraps Stream in OnResponse instead of requiring a full body buffer.
	if !buffer || isEventStream(out.ContentType) {
		out.Stream = &cancelCloser{ReadCloser: resp.Body, cancel: cancel}
		return out, nil
	}
	defer cancel()
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, f.maxResp+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		if isTimeout(err) {
			return nil, gwerr.UpstreamTimeout(err)
		}
		return nil, gwerr.UpstreamUnavailable(err)
	}
	if int64(len(raw)) > f.maxResp {
		return nil, gwerr.UpstreamResponseTooLarge()
	}
	out.Raw = raw
	return out, nil
}

type cancelCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelCloser) Close() error {
	err := c.ReadCloser.Close()
	if c.cancel != nil {
		c.cancel()
	}
	return err
}

func isEventStream(ct string) bool {
	return strings.Contains(strings.ToLower(ct), "text/event-stream")
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

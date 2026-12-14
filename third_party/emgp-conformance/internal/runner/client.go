package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/emgp-project/conformance/internal/config"
)

type Client struct {
	cfg     config.Config
	http    *http.Client
	token   string
	maxBody int64
}

type MCPResponse struct {
	Status      int
	Header      http.Header
	Body        map[string]any
	Raw         []byte
	ContentType string
}

func NewClient(cfg config.Config, token string) (*Client, error) {
	timeout, err := time.ParseDuration(cfg.Gateway.Timeout)
	if err != nil {
		return nil, err
	}
	return &Client{
		cfg: cfg,
		http: &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			return http.ErrUseLastResponse
		}},
		token:   token,
		maxBody: cfg.Run.MaxBodyBytes,
	}, nil
}

func (c *Client) Send(ctx context.Context, endpoint string, body map[string]any, methodHeader, nameHeader, protocolHeader string, tokenOverride *string) (MCPResponse, error) {
	return c.send(ctx, endpoint, body, methodHeader, nameHeader, protocolHeader, tokenOverride, nil)
}

func (c *Client) send(ctx context.Context, endpoint string, body map[string]any, methodHeader, nameHeader, protocolHeader string, tokenOverride *string, extra http.Header) (MCPResponse, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return MCPResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return MCPResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range c.cfg.Gateway.Headers {
		if !strings.EqualFold(k, "Authorization") && !strings.EqualFold(k, "Host") &&
			!strings.EqualFold(k, "Mcp-Method") && !strings.EqualFold(k, "Mcp-Name") &&
			!strings.EqualFold(k, "MCP-Protocol-Version") {
			req.Header.Set(k, v)
		}
	}
	// Protocol headers are deliberately set last so static configuration cannot
	// accidentally mask a test's intended mismatch case.
	if methodHeader != "" {
		req.Header.Set("Mcp-Method", methodHeader)
	}
	if nameHeader != "" {
		req.Header.Set("Mcp-Name", nameHeader)
	}
	if protocolHeader != "" {
		req.Header.Set("MCP-Protocol-Version", protocolHeader)
	}
	token := c.token
	if tokenOverride != nil {
		token = *tokenOverride
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, vs := range extra {
		if len(vs) == 0 {
			continue
		}
		req.Header.Set(k, vs[0])
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return MCPResponse{}, err
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, c.maxBody+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return MCPResponse{}, err
	}
	if int64(len(raw)) > c.maxBody {
		return MCPResponse{}, fmt.Errorf("response exceeded configured max_body_bytes (%d)", c.maxBody)
	}
	result := MCPResponse{Status: resp.StatusCode, Header: resp.Header.Clone(), Raw: raw, ContentType: resp.Header.Get("Content-Type")}
	if len(bytes.TrimSpace(raw)) > 0 && strings.Contains(strings.ToLower(result.ContentType), "application/json") {
		if err := json.Unmarshal(raw, &result.Body); err != nil {
			return result, fmt.Errorf("decode JSON-RPC response: %w", err)
		}
	}
	return result, nil
}

func rpcRequest(id string, method, name string, args map[string]any, protocolVersion string) map[string]any {
	params := map[string]any{"_meta": map[string]any{
		"io.modelcontextprotocol/protocolVersion":    protocolVersion,
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "emgp-conformance", "version": "0.2.0"},
	}}
	if name != "" {
		params["name"] = name
	}
	if args != nil {
		params["arguments"] = args
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
}

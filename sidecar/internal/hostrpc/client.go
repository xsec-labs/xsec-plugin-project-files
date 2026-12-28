package hostrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const (
	EnvRPCURL            = "XSEC_HOST_RPC_URL"
	EnvLegacyRPCEndpoint = "XSEC_PLUGIN_HOST_RPC_ENDPOINT"

	MethodContextResolve = "host.context.resolve"
	MethodFSRootResolve  = "host.fs.root.resolve"

	defaultTimeout  = 10 * time.Second
	maxResponseSize = 1 << 20
)

// RPCError represents a JSON-RPC 2.0 error returned by the Desktop Host.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("host rpc error %d: %s", e.Code, e.Message)
}

// RootBinding is returned by host.fs.root.resolve.
type RootBinding struct {
	ProjectID string `json:"projectId"`
	RootPath  string `json:"rootPath"`
	ReadOnly  bool   `json:"readOnly"`
}

// Client invokes Host SDK v2 methods over Desktop's loopback /plugin-host-rpc endpoint.
type Client struct {
	endpoint   string
	httpClient *http.Client
	nextID     atomic.Int64
}

// EndpointFromEnv returns the configured Host RPC URL when running embedded in Desktop.
func EndpointFromEnv() (string, bool) {
	if v, ok := os.LookupEnv(EnvRPCURL); ok {
		return strings.TrimSpace(v), true
	}
	if v, ok := os.LookupEnv(EnvLegacyRPCEndpoint); ok {
		return strings.TrimSpace(v), true
	}
	return "", false
}

// New validates endpoint (must be loopback http) and returns a Client.
func New(endpoint string) (*Client, error) {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return nil, errors.New("hostrpc: endpoint is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("hostrpc: invalid loopback endpoint %q", trimmed)
	}
	return &Client{
		endpoint: trimmed,
		httpClient: &http.Client{
			Timeout:       defaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func isLoopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// ResolveProjectRoot verifies the tool token and resolves the bound workspace root path.
func (c *Client) ResolveProjectRoot(ctx context.Context, token, tool string) (RootBinding, error) {
	if _, err := c.call(ctx, token, MethodContextResolve, map[string]any{"tool": tool}); err != nil {
		return RootBinding{}, err
	}
	raw, err := c.call(ctx, token, MethodFSRootResolve, map[string]any{})
	if err != nil {
		return RootBinding{}, err
	}
	var out RootBinding
	if err := json.Unmarshal(raw, &out); err != nil {
		return RootBinding{}, fmt.Errorf("hostrpc: decode root binding: %w", err)
	}
	if strings.TrimSpace(out.RootPath) == "" {
		return RootBinding{}, errors.New("hostrpc: empty workspace rootPath")
	}
	return out, nil
}

func (c *Client) call(ctx context.Context, token, method string, params any) (json.RawMessage, error) {
	bearer := strings.TrimSpace(token)
	if bearer == "" {
		return nil, errors.New("hostrpc: bearer token is required")
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      c.nextID.Add(1),
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, fmt.Errorf("hostrpc: marshal %s: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("hostrpc: build %s request: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hostrpc: %s transport error: %w", method, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("hostrpc: read %s response: %w", method, err)
	}
	if len(raw) > maxResponseSize {
		return nil, fmt.Errorf("hostrpc: %s response exceeds limit", method)
	}
	return decodeResult(method, resp.StatusCode, raw)
}

func decodeResult(method string, status int, raw []byte) (json.RawMessage, error) {
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *RPCError       `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("hostrpc: %s HTTP %d invalid JSON: %w", method, status, err)
	}
	if env.Error != nil {
		return nil, env.Error
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("hostrpc: %s failed with HTTP %d", method, status)
	}
	return env.Result, nil
}

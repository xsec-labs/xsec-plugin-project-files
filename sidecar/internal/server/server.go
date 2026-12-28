package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/fsops"
	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/hostrpc"
	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/mcpsdk"
)

const (
	ServerName = "xsec-project-files-mcp"
	Version    = "1.1.0"
)

// Options configures the project-files MCP server.
type Options struct {
	Host           *hostrpc.Client
	StandaloneRoot string
}

// Server serves read-only project file browsing and search over stdio MCP.
type Server struct {
	host           *hostrpc.Client
	standaloneRoot string
	mcp            *mcpsdk.StdioServer
}

// New constructs the MCP server and registers all project-files tools.
func New(opts Options) (*Server, error) {
	if opts.Host == nil && strings.TrimSpace(opts.StandaloneRoot) == "" {
		return nil, errors.New("server: either Host RPC client or StandaloneRoot is required")
	}
	s := &Server{
		host:           opts.Host,
		standaloneRoot: strings.TrimSpace(opts.StandaloneRoot),
	}
	s.mcp = mcpsdk.NewStdioServer(&mcpsdk.Implementation{Name: ServerName, Version: Version}, &mcpsdk.ServerOptions{
		Capabilities: &mcpsdk.ServerCapabilities{
			Tools: &mcpsdk.ToolCapabilities{},
		},
	})
	for _, tool := range toolDescriptors() {
		s.mcp.AddTool(tool, s.handleCall)
	}
	return s, nil
}

// ModeName reports embedded or standalone mode.
func (s *Server) ModeName() string {
	if s.host != nil {
		return "embedded"
	}
	return "standalone"
}

// Run serves MCP requests until ctx is cancelled or EOF.
func (s *Server) Run(ctx context.Context, transport mcpsdk.Transport) error {
	return s.mcp.Run(ctx, transport)
}

func (s *Server) handleCall(ctx context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	root, err := s.resolveRoot(ctx, req)
	if err != nil {
		return toolError(err.Error()), nil
	}
	payload, err := dispatch(root, req.Params.Name, req.Params.Arguments)
	if err != nil {
		return toolError(err.Error()), nil
	}
	return toolResult(payload)
}

func (s *Server) resolveRoot(ctx context.Context, req *mcpsdk.CallToolRequest) (string, error) {
	if s.host == nil {
		return s.standaloneRoot, nil
	}
	token := contextHandleFrom(req.Params.Meta)
	if token == "" {
		return "", errors.New("embedded project-files-mcp requires a Host context token")
	}
	binding, err := s.host.ResolveProjectRoot(ctx, token, req.Params.Name)
	if err != nil {
		return "", err
	}
	return binding.RootPath, nil
}

func dispatch(root, name string, rawArgs json.RawMessage) (any, error) {
	switch name {
	case "project_files_list":
		var in struct {
			Path string `json:"path"`
		}
		if err := decodeStrict(rawArgs, &in); err != nil {
			return nil, err
		}
		entries, err := fsops.List(root, in.Path)
		if err != nil {
			return nil, err
		}
		return map[string]any{"entries": entries}, nil
	case "project_files_read":
		var in struct {
			Path string `json:"path"`
		}
		if err := decodeStrict(rawArgs, &in); err != nil {
			return nil, err
		}
		return fsops.Read(root, in.Path)
	case "project_files_search":
		var in struct {
			Query      string `json:"query"`
			MaxResults int    `json:"maxResults"`
		}
		if err := decodeStrict(rawArgs, &in); err != nil {
			return nil, err
		}
		matches, err := fsops.Search(root, in.Query, in.MaxResults)
		if err != nil {
			return nil, err
		}
		return map[string]any{"matches": matches}, nil
	default:
		return nil, fmt.Errorf("unknown project-files tool: %s", name)
	}
}

func toolDescriptors() []*mcpsdk.Tool {
	objSchema := map[string]any{"type": "object", "additionalProperties": true}
	return []*mcpsdk.Tool{
		{Name: "project_files_list", Description: "List files and directories inside the bound project workspace.", InputSchema: objSchema},
		{Name: "project_files_read", Description: "Read a UTF-8 text file inside the bound project workspace.", InputSchema: objSchema},
		{Name: "project_files_search", Description: "Search UTF-8 text files inside the bound project workspace.", InputSchema: objSchema},
	}
}

func contextHandleFrom(meta map[string]any) string {
	for _, key := range []string{"xsecContextHandle", "contextHandle", "hostToken"} {
		if raw, ok := meta[key].(string); ok && strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	return ""
}

func decodeStrict(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		trimmed = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("参数无效: %w", err)
	}
	return nil
}

func toolResult(payload any) (*mcpsdk.CallToolResult, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: string(raw)}},
	}, nil
}

func toolError(msg string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		IsError: true,
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: msg}},
	}
}

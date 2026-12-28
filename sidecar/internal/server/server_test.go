package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/hostrpc"
)

func TestEmbeddedProjectFilesMCPUsesHostRootAndFailsClosed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("xsec decoupled\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	hostSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer valid-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]any{"code": -32001, "message": "unauthorized"}})
			return
		}
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case hostrpc.MethodContextResolve:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"projectId": "prj-1", "role": "parent"}})
		case hostrpc.MethodFSRootResolve:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"projectId": "prj-1", "rootPath": root, "readOnly": true}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unknown"}})
		}
	}))
	defer hostSrv.Close()

	hc, err := hostrpc.New(hostSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{Host: hc})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	st, ct := sdk.NewInMemoryTransports()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _ = srv.Run(runCtx, st) }()

	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	listRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "project_files_list",
		Meta:      sdk.Meta{"xsecContextHandle": "valid-tok"},
		Arguments: map[string]any{"path": ""},
	})
	if err != nil || listRes.IsError || !strings.Contains(listRes.Content[0].(*sdk.TextContent).Text, "notes.txt") {
		t.Fatalf("project_files_list failed: err=%v res=%+v", err, listRes)
	}

	readRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "project_files_read",
		Meta:      sdk.Meta{"xsecContextHandle": "valid-tok"},
		Arguments: map[string]any{"path": "notes.txt"},
	})
	if err != nil || readRes.IsError || !strings.Contains(readRes.Content[0].(*sdk.TextContent).Text, "xsec decoupled") {
		t.Fatalf("project_files_read failed: err=%v res=%+v", err, readRes)
	}

	denied, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "project_files_read",
		Meta:      sdk.Meta{"xsecContextHandle": "bad-tok"},
		Arguments: map[string]any{"path": "notes.txt"},
	})
	if err != nil || !denied.IsError {
		t.Fatalf("expected unauthorized refusal, got err=%v res=%+v", err, denied)
	}
}

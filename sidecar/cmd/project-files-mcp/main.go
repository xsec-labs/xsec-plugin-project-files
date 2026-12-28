// Command project-files-mcp is the decoupled read-only workspace file browser MCP sidecar for io.xsec.project-files.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/hostrpc"
	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/mcpsdk"
	"github.com/xsec-labs/xsec-plugin-project-files/sidecar/internal/server"
)

const standaloneRootEnv = "PROJECT_FILES_ROOT"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var hostClient *hostrpc.Client
	if endpoint, ok := hostrpc.EndpointFromEnv(); ok && endpoint != "" {
		var err error
		hostClient, err = hostrpc.New(endpoint)
		if err != nil {
			return err
		}
	}
	srv, err := server.New(server.Options{
		Host:           hostClient,
		StandaloneRoot: os.Getenv(standaloneRootEnv),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "project_files_mcp.started mode=%s\n", srv.ModeName())
	return srv.Run(context.Background(), &mcpsdk.StdioTransport{})
}

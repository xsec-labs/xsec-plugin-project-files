package mcpsdk

import (
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type (
	StdioServer      = sdk.Server
	StdioToolHandler = sdk.ToolHandler
	StdioTransport   = sdk.StdioTransport

	Transport  = sdk.Transport
	Connection = sdk.Connection

	Tool            = sdk.Tool
	Content         = sdk.Content
	TextContent     = sdk.TextContent
	CallToolRequest = sdk.CallToolRequest
	CallToolResult  = sdk.CallToolResult

	Implementation     = sdk.Implementation
	ServerOptions      = sdk.ServerOptions
	ServerCapabilities = sdk.ServerCapabilities
	ToolCapabilities   = sdk.ToolCapabilities

	JSONRPCMessage  = jsonrpc.Message
	JSONRPCRequest  = jsonrpc.Request
	JSONRPCResponse = jsonrpc.Response
	JSONRPCError    = jsonrpc.Error
)

func NewStdioServer(implementation *Implementation, options *ServerOptions) *StdioServer {
	return sdk.NewServer(implementation, options)
}

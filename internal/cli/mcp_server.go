// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
)

const (
	mcpJSONRPCVersion = "2.0"
	mcpKeyType        = "type"
	mcpTypeObject     = "object"
	mcpTypeString     = "string"
	mcpKeyNode        = "node"
	mcpKeyError       = "error"
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// MCPServer implements a zero-dependency stdio JSON-RPC 2.0 Model Context Protocol server (v1.12 §4).
type MCPServer struct {
	API        *APIClient
	AllowWrite bool
}

// RunMCP starts the stdio MCP server (`nezia mcp [--allow-write]`).
func RunMCP(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && isHelpArg(args[0]) {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia mcp [-allow-write] [-context <path>]")
		return 0
	}
	fs := flag.NewFlagSet("nezia mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	allowWrite := fs.Bool("allow-write", false, "Enable guarded mutating MCP tools (default: read-only)")
	ctxPath := fs.String("context", DefaultContextPath(), "CLI context YAML path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", *ctxPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "nezia mcp: %v\n", err)
		return 1
	}
	srv := &MCPServer{API: apiCli, AllowWrite: *allowWrite}
	if err := srv.ServeStdio(context.Background(), os.Stdin, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "nezia mcp error: %v\n", err)
		return 1
	}
	return 0
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 requests from r and writes responses to w.
func (m *MCPServer) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(mcpResponse{JSONRPC: mcpJSONRPCVersion, Error: &mcpError{Code: -32700, Message: "parse error"}})
			continue
		}
		// JSON-RPC 2.0 notifications omit "id" and MUST NOT receive a response (M-32).
		// Using json.RawMessage also preserves numeric id: 0 cleanly.
		if len(req.ID) == 0 {
			continue
		}
		resp := m.handleRequest(ctx, &req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (m *MCPServer) handleRequest(ctx context.Context, req *mcpRequest) mcpResponse {
	switch req.Method {
	case "initialize":
		return mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    "nezia-mcp",
					"version": buildinfo.Version,
				},
			},
		}
	case "ping":
		return mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Result: map[string]any{"tools": m.listTools()}}
	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			return mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Error: &mcpError{Code: -32602, Message: "invalid tools/call params"}}
		}
		cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		out, isErr := m.dispatchTool(cctx, call.Name, call.Arguments)
		raw, _ := json.MarshalIndent(out, "", "  ")
		return mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      req.ID,
			Result: map[string]any{
				"isError": isErr,
				"content": []map[string]any{{mcpKeyType: "text", "text": string(raw)}},
			},
		}
	default:
		return mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: req.ID, Error: &mcpError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

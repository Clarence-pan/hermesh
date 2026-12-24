package unsandboxed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hermeshai/hermesh/internal/localipc"
)

const (
	EnvSocket         = "HERMESH_UNSANDBOXED_SOCKET"
	EnvToken          = "HERMESH_UNSANDBOXED_TOKEN"
	EnvHerToken       = "HERMESH_UNSANDBOXED_HER_TOKEN"
	EnvConversationID = "HERMESH_CONVERSATION"
)

// ServeMCP 是 `hermeshd unsandboxed-mcp`：ACP 会话里的 stdio MCP，把调用转到 hermeshd。
func ServeMCP(ctx context.Context) error {
	sock, token := os.Getenv(EnvSocket), os.Getenv(EnvToken)
	if sock == "" || token == "" {
		return errors.New("hermeshd starts this for a sandboxed coding agent: HERMESH_UNSANDBOXED_SOCKET and HERMESH_UNSANDBOXED_TOKEN are not set")
	}
	sessionID := os.Getenv("HERMESH_SESSION")
	call := bridgeClient(sock, token, sessionID, "")
	s := mcp.NewServer(&mcp.Implementation{Name: "hermesh-unsandboxed", Title: "Hermesh unsandboxed bash", Version: "1"}, &mcp.ServerOptions{
		Instructions: "run_unsandboxed_bash runs a command on the host outside macOS sandbox-exec. Use it only when the sandboxed bash tool cannot do the job. Every call needs a non-empty reason and waits for the owner to Allow Once or Deny. There is no always-allow.",
	})
	s.AddTool(&mcp.Tool{
		Name:        "run_unsandboxed_bash",
		Title:       "Run a command outside the sandbox",
		Description: "Run a bash command on the host outside sandbox-exec. command and reason are required. cwd defaults to the session workspace. timeout_ms or timeout_seconds are optional (default 120s, max 600s). The owner must approve every call.",
		InputSchema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"command", "reason"},
			"properties": map[string]any{
				"command":         map[string]any{"type": "string", "description": "The bash command to execute"},
				"reason":          map[string]any{"type": "string", "description": "Why this command must run outside the sandbox"},
				"cwd":             map[string]any{"type": "string", "description": "Working directory; defaults to the session workspace"},
				"timeout_ms":      map[string]any{"type": "integer", "description": "Timeout in milliseconds"},
				"timeout_seconds": map[string]any{"type": "integer", "description": "Timeout in seconds"},
			},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args Request
		_ = json.Unmarshal(req.Params.Arguments, &args)
		if err := Validate(args); err != nil {
			return toolError(err), nil
		}
		res, err := call(ctx, args)
		if err != nil {
			return toolError(err), nil
		}
		text := Format(res)
		if res.Denied || res.Error != "" && res.ExitCode != 0 && res.Stdout == "" {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: true}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
	})
	return s.Run(ctx, &mcp.StdioTransport{})
}

func toolError(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}, IsError: true}
}

func bridgeClient(sock, token, sessionID, conversationID string) func(context.Context, Request) (Result, error) {
	hc := &http.Client{Timeout: 35 * time.Minute, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return localipc.Dial(ctx, sock)
	}}}
	return func(ctx context.Context, req Request) (Result, error) {
		req.Token = token
		if req.SessionID == "" {
			req.SessionID = sessionID
		}
		if req.ConversationID == "" {
			req.ConversationID = conversationID
		}
		b, _ := json.Marshal(req)
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://hermeshd/run", bytes.NewReader(b))
		if err != nil {
			return Result{}, err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		res, err := hc.Do(r)
		if err != nil {
			return Result{}, fmt.Errorf("hermeshd: %w", err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		var out Result
		if json.Unmarshal(body, &out) != nil {
			if res.StatusCode != http.StatusOK {
				return Result{}, fmt.Errorf("hermeshd: %s", res.Status)
			}
			return Result{}, fmt.Errorf("hermeshd: bad response")
		}
		if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusBadRequest {
			if out.Error != "" {
				return out, errors.New(out.Error)
			}
			return out, fmt.Errorf("hermeshd: %s", res.Status)
		}
		return out, nil
	}
}

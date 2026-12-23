package machine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/hermeshai/hermesh/internal/localipc"
	"github.com/hermeshai/hermesh/internal/paths"
	rt "github.com/hermeshai/hermesh/internal/runtime"
	"github.com/hermeshai/hermesh/internal/sandbox"
	"github.com/hermeshai/hermesh/internal/unsandboxed"
)

// unsandboxedBridge 是沙箱内 Agent 连 hermeshd 的认证桥。
type unsandboxedBridge struct {
	mu     sync.Mutex
	path   string
	tokens map[string]string // token → session id
	byID   map[string]string
	herTok string
}

func (n *Machine) prepareUnsandboxed() {
	path := paths.Unsandboxed(n.cfg.DataDir, n.MachineID())
	n.unsandboxed.mu.Lock()
	n.unsandboxed.path = path
	if n.unsandboxed.herTok == "" {
		n.unsandboxed.herTok = randomToken()
	}
	n.unsandboxed.mu.Unlock()
}

func (n *Machine) serveUnsandboxed(ctx context.Context) {
	n.unsandboxed.mu.Lock()
	path := n.unsandboxed.path
	n.unsandboxed.mu.Unlock()
	if path == "" {
		n.prepareUnsandboxed()
		n.unsandboxed.mu.Lock()
		path = n.unsandboxed.path
		n.unsandboxed.mu.Unlock()
	}
	ln, err := localipc.Listen(path)
	if err != nil {
		n.log.Warn("unsandboxed socket", "err", err)
		return
	}

	h := unsandboxed.Handler{
		Open:    sandbox.BridgeOpen,
		Auth:    n.authUnsandboxed,
		Approve: n.approveUnsandboxed,
		Workdir: n.unsandboxedWorkdir,
	}
	mux := http.NewServeMux()
	mux.Handle("POST /run", h)
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	srv := &http.Server{Handler: mux, Protocols: &protocols, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close()
		os.Remove(path)
	}()
	srv.Serve(ln)
}

func (n *Machine) authUnsandboxed(token, sessionID, conversationID string) (string, error) {
	if token == "" {
		return "", errors.New("unauthorized")
	}
	n.unsandboxed.mu.Lock()
	herTok := n.unsandboxed.herTok
	sid := n.unsandboxed.tokens[token]
	n.unsandboxed.mu.Unlock()
	if sid != "" {
		if sessionID != "" && sessionID != sid {
			return "", errors.New("unauthorized")
		}
		return sid, nil
	}
	if herTok != "" && token == herTok {
		if n.sessions == nil {
			return "", errors.New("unauthorized")
		}
		if conversationID != "" {
			if id := n.sessions.SessionForHerConversation(conversationID); id != "" {
				return id, nil
			}
		}
		if sessionID != "" {
			if s, err := n.sessions.Store().Session(sessionID); err == nil && s != nil {
				return sessionID, nil
			}
		}
		return "", errors.New("unauthorized")
	}
	return "", errors.New("unauthorized")
}

func (n *Machine) approveUnsandboxed(ctx context.Context, sessionID, command, reason, cwd string) (bool, string, error) {
	if n.sessions == nil {
		return false, "no session", errors.New("no session")
	}
	res, err := n.sessions.GateUnsandboxed(ctx, sessionID, command, reason, cwd)
	if err != nil {
		return false, err.Error(), err
	}
	if res.CancelTurn {
		return false, "unsandboxed execution cancelled", nil
	}
	return res.Allowed, res.Feedback, nil
}

func (n *Machine) unsandboxedWorkdir(sessionID string) string {
	if n.sessions == nil {
		return ""
	}
	return n.sessions.SessionWorkdir(sessionID)
}

func (n *Machine) ensureUnsandboxedTokenLocked(sessionID string) string {
	token := n.unsandboxed.byID[sessionID]
	if token == "" {
		token = randomToken()
		if n.unsandboxed.tokens == nil {
			n.unsandboxed.tokens, n.unsandboxed.byID = map[string]string{}, map[string]string{}
		}
		n.unsandboxed.tokens[token], n.unsandboxed.byID[sessionID] = sessionID, token
	}
	return token
}

func randomToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// sessionAgentMCPServers 给 Coding agent 注入 MCP。默认仍是空列表；仅沙箱与开关都打开时加上沙箱外执行工具。
func (n *Machine) sessionAgentMCPServers(sessionID string) []rt.MCPServer {
	return append(n.mcpServers(sessionID), n.unsandboxedMCP(sessionID)...)
}

// sessionAgentExtraEnv 在会话 CLI 环境之外，给沙箱内 Coding agent 带上桥接 socket 与会话 token。
func (n *Machine) sessionAgentExtraEnv(sessionID string) map[string]string {
	env := n.sessionExtraEnv(sessionID)
	extra := n.unsandboxedExtraEnv(sessionID)
	if len(extra) == 0 {
		return env
	}
	if env == nil {
		env = map[string]string{}
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func (n *Machine) unsandboxedExtraEnv(sessionID string) map[string]string {
	if sessionID == "" || !sandbox.Supported() || !sandbox.BridgeOpen() {
		return nil
	}
	n.unsandboxed.mu.Lock()
	sock := n.unsandboxed.path
	var token string
	if sock != "" {
		token = n.ensureUnsandboxedTokenLocked(sessionID)
	}
	n.unsandboxed.mu.Unlock()
	if sock == "" || token == "" {
		return nil
	}
	return map[string]string{
		unsandboxed.EnvSocket: sock,
		unsandboxed.EnvToken:  token,
	}
}

func (n *Machine) unsandboxedMCP(sessionID string) []rt.MCPServer {
	if sessionID == "" || !sandbox.Supported() || !sandbox.BridgeOpen() {
		return nil
	}
	if n.sessions != nil {
		if s, err := n.sessions.Store().Session(sessionID); err == nil && isHerSessionRecord(s) {
			return nil
		}
	}
	n.unsandboxed.mu.Lock()
	sock := n.unsandboxed.path
	var token string
	if sock != "" {
		token = n.ensureUnsandboxedTokenLocked(sessionID)
	}
	n.unsandboxed.mu.Unlock()
	if sock == "" || token == "" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return nil
	}
	return []rt.MCPServer{{
		Name:    "hermesh-unsandboxed",
		Command: exe,
		Args:    []string{"unsandboxed-mcp"},
		Env: map[string]string{
			unsandboxed.EnvSocket: sock,
			unsandboxed.EnvToken:  token,
			"HERMESH_SESSION":     sessionID,
		},
	}}
}

func (n *Machine) appendUnsandboxedHerEnv(env []string) []string {
	if !sandbox.Supported() || !sandbox.BridgeOpen() {
		return env
	}
	n.unsandboxed.mu.Lock()
	sock := n.unsandboxed.path
	tok := n.unsandboxed.herTok
	n.unsandboxed.mu.Unlock()
	if sock == "" || tok == "" {
		return env
	}
	return append(env, unsandboxed.EnvSocket+"="+sock, unsandboxed.EnvHerToken+"="+tok)
}

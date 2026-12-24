package kernel

import (
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/workspace"
)

// scratchWorkdir 返回这条临时工作区会话实际使用的目录。
// 新会话把独立路径记在 WorktreePath；旧会话没有该字段，继续用共享 scratch 目录。
func (e *Engine) scratchWorkdir(sess *sessionv1.Session) string {
	if sess != nil {
		if p := strings.TrimSpace(sess.GetWorkspaceStrategy().GetWorktreePath()); p != "" {
			return filepath.Clean(p)
		}
	}
	return e.scratchDir
}

// ensureScratchWorkdir 保证目录存在。旧会话的共享目录在 Open 时已经建过。
func (e *Engine) ensureScratchWorkdir(sess *sessionv1.Session) (string, error) {
	dir := e.scratchWorkdir(sess)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// allocScratchWorkdir 在开关打开时给新会话分配独立目录。
// 开关关闭时返回空字符串，调用方继续用共享 scratch 目录。
func (e *Engine) allocScratchWorkdir(sessionID string) (string, error) {
	workspace.EnsureIsolatedForTest()
	if !workspace.Current().UniqueDirs {
		return "", nil
	}
	prefix, err := workspace.CurrentExpandedPrefix()
	if err != nil {
		return "", connect.NewError(connect.CodeFailedPrecondition, err)
	}
	dir, err := workspace.AllocDir(prefix, sessionID)
	if err != nil {
		return "", connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return dir, nil
}

func scratchSettingsFrom(cfg workspace.Config) (*sessionv1.ScratchWorkspaceSettings, error) {
	expanded, err := workspace.ExpandPrefix(cfg.ScratchPrefix, "")
	if err != nil {
		return nil, err
	}
	prefix := cfg.ScratchPrefix
	if strings.TrimSpace(prefix) == "" {
		prefix = workspace.DefaultPrefix
	}
	return &sessionv1.ScratchWorkspaceSettings{
		Prefix:        prefix,
		DefaultPrefix: workspace.DefaultPrefix,
		ExpandedPath:  expanded,
		ConfigPath:    workspace.ConfigPath(),
		UniqueDirs:    cfg.UniqueDirs,
	}, nil
}

// GetScratchWorkspaceSettings 读 hermeshd.toml 的 [workspace]。
func (e *Engine) GetScratchWorkspaceSettings() (*sessionv1.ScratchWorkspaceSettings, error) {
	cfg, err := workspace.Load(workspace.ConfigPath())
	if err != nil {
		return nil, err
	}
	return scratchSettingsFrom(cfg)
}

// SetScratchWorkspaceSettings 写回前缀和开关。前缀留空恢复默认。
func (e *Engine) SetScratchWorkspaceSettings(in *sessionv1.ScratchWorkspaceSettings) (*sessionv1.ScratchWorkspaceSettings, error) {
	cfg := workspace.Defaults()
	if in != nil {
		cfg.ScratchPrefix = in.GetPrefix()
		cfg.UniqueDirs = in.GetUniqueDirs()
	}
	if err := workspace.Save(workspace.ConfigPath(), cfg); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return e.GetScratchWorkspaceSettings()
}

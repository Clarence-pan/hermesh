// Package sandbox 用 macOS sandbox-exec 给 Her 和 Coding agents 加黑名单隔离。
// 默认关闭。Hermesh 主程序和 hermeshd 本身不进沙箱。
package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/hermeshai/hermesh/internal/paths"
)

const (
	MatchTree = "tree" // 目录及所有子目录
	MatchFile = "file" // 单个文件
	MatchGlob = "glob" // 通配符

	DenyRW    = "deny_rw"    // 禁止读写
	DenyWrite = "deny_write" // 仅禁止写入
)

// Rule 是一条黑名单。Path 存储时保留 ~。
type Rule struct {
	Path  string `toml:"path" json:"path"`
	Match string `toml:"match" json:"match"`
	Deny  string `toml:"deny" json:"deny"`
}

// Config 是 hermeshd.toml 里的 [sandbox] 段。
type Config struct {
	Enabled              bool   `toml:"enabled"`
	AllowUnsandboxedExec bool   `toml:"allow_unsandboxed_exec"`
	Rules                []Rule `toml:"rules"`
	Path                 string `toml:"-"`
}

type fileRoot struct {
	Sandbox *fileSection `toml:"sandbox"`
}

type fileSection struct {
	Enabled              bool   `toml:"enabled"`
	AllowUnsandboxedExec bool   `toml:"allow_unsandboxed_exec"`
	Rules                []Rule `toml:"rules"`
}

// ConfigPath 与自动审批共用 hermeshd.toml。
func ConfigPath() string {
	if v := strings.TrimSpace(os.Getenv("HERMESH_CONFIG")); v != "" {
		return v
	}
	return filepath.Join(paths.CLIHome(), "hermeshd.toml")
}

// ProfilePath 是生成后的 Seatbelt profile。
func ProfilePath() string {
	return filepath.Join(paths.DataDir(), "sandbox", "agents.sb")
}

// Defaults 是文件不存在时的配置：关闭、无规则、不允许沙箱外执行。
func Defaults() Config {
	return Config{Enabled: false, AllowUnsandboxedExec: false}
}

// BridgeOpen 表示沙箱与「允许沙箱外执行」都已打开。工具注入还要求本机支持 sandbox-exec。
func BridgeOpen() bool {
	cfg := Current()
	return cfg.Enabled && cfg.AllowUnsandboxedExec
}

// Load 读取 path。文件不存在等于默认关闭。
func Load(path string) (Config, error) {
	cfg := Defaults()
	cfg.Path = path
	if path == "" {
		return cfg, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return Config{}, err
	}
	if st.IsDir() {
		return Config{}, fmt.Errorf("sandbox config %s is a directory", path)
	}
	var root fileRoot
	if _, err := toml.DecodeFile(path, &root); err != nil {
		return Config{}, fmt.Errorf("parse sandbox config: %w", err)
	}
	if root.Sandbox != nil {
		cfg.Enabled = root.Sandbox.Enabled
		cfg.AllowUnsandboxedExec = root.Sandbox.AllowUnsandboxedExec
		cfg.Rules = normalizeRules(root.Sandbox.Rules)
	}
	return cfg, nil
}

func normalizeRules(in []Rule) []Rule {
	var out []Rule
	for _, r := range in {
		r.Path = strings.TrimSpace(r.Path)
		r.Match = strings.ToLower(strings.TrimSpace(r.Match))
		r.Deny = strings.ToLower(strings.TrimSpace(r.Deny))
		if r.Path == "" {
			continue
		}
		if r.Match == "" {
			r.Match = inferMatch(r.Path)
		}
		if r.Match != MatchTree && r.Match != MatchFile && r.Match != MatchGlob {
			continue
		}
		if r.Deny != DenyRW && r.Deny != DenyWrite {
			continue
		}
		out = append(out, r)
	}
	return out
}

func inferMatch(path string) string {
	if strings.ContainsAny(path, "*?[") {
		return MatchGlob
	}
	if strings.HasSuffix(path, "/") {
		return MatchTree
	}
	return MatchTree
}

// Save 把 [sandbox] 写回 toml，并保留文件里已有的 [auto_approval] 和 [workspace]。
func Save(path string, cfg Config) error {
	if path == "" {
		return fmt.Errorf("sandbox config path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	sec := fileSection{Enabled: cfg.Enabled, AllowUnsandboxedExec: cfg.AllowUnsandboxedExec, Rules: normalizeRules(cfg.Rules)}
	root := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		var keep map[string]any
		if _, err := toml.Decode(string(raw), &keep); err == nil {
			for k, v := range keep {
				if k != "sandbox" {
					root[k] = v
				}
			}
		}
	}
	var buf strings.Builder
	buf.WriteString("# hermeshd configuration.\n")
	buf.WriteString("# [auto_approval], [sandbox] and [workspace] share this file.\n\n")
	enc := toml.NewEncoder(&buf)
	root["sandbox"] = sec
	if err := enc.Encode(root); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(buf.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// 运行时按 mtime 重读配置，改设置后不必重启 daemon。
var (
	cacheMu    sync.Mutex
	cacheCfg   Config
	cachePath  string
	cacheMtime time.Time
)

// Current 返回当前配置，文件变化后自动重读。
func Current() Config {
	path := ConfigPath()
	st, err := os.Stat(path)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if err == nil && path == cachePath && !st.ModTime().After(cacheMtime) && cacheCfg.Path != "" {
		return cacheCfg
	}
	cfg, loadErr := Load(path)
	if loadErr != nil {
		return Defaults()
	}
	cacheCfg = cfg
	cachePath = path
	if err == nil {
		cacheMtime = st.ModTime()
	} else {
		cacheMtime = time.Time{}
	}
	return cfg
}

// Invalidate 丢掉缓存，下次 Current 重新读盘。
func Invalidate() {
	cacheMu.Lock()
	cacheMtime = time.Time{}
	cacheCfg = Config{}
	cachePath = ""
	cacheMu.Unlock()
}

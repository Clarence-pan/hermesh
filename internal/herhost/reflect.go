package herhost

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	rt "github.com/hermeshai/hermesh/internal/runtime"
)

// isolatedHomeFiles 是反思进程跑模型所需的最小配置，不含 sessions。
var isolatedHomeFiles = []string{"config.toml", "models.toml", "credentials.toml", "credentials.stamp"}

// DefaultHerHome 是真实 Her 数据目录：HER_HOME，否则 ~/.her。
func DefaultHerHome() string {
	if v := strings.TrimSpace(os.Getenv("HER_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".her")
}

// PrepareIsolatedHome 建一个临时 HER_HOME，只拷模型/凭据配置，不带真实 sessions。
func PrepareIsolatedHome(realHome string) (string, error) {
	dir, err := os.MkdirTemp("", "her-reflect-home-*")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if realHome != "" {
		for _, name := range isolatedHomeFiles {
			if err := copyIfExists(filepath.Join(realHome, name), filepath.Join(dir, name)); err != nil {
				_ = os.RemoveAll(dir)
				return "", err
			}
		}
		if err := copyDirIfExists(filepath.Join(realHome, "models"), filepath.Join(dir, "models")); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

// WriteCorpusJailMarker 在语料目录放标记，让 her 的 read 把路径锁在该目录内。
func WriteCorpusJailMarker(corpus string) error {
	return os.WriteFile(filepath.Join(corpus, ".her-read-root"), []byte("reflection corpus\n"), 0o600)
}

// ReflectArgs 是反思 her exec 的参数：只读、不落盘、关掉 MCP。
func ReflectArgs(dir, prompt string) []string {
	return []string{
		"-c", "mcp.enabled=false",
		"-c", "browser.enabled=false",
		"exec",
		"--no-save",
		"--output", "stream-json",
		"--tools", "read",
		"--permission-mode", "manual",
		"--cwd", dir,
		prompt,
	}
}

// ReflectEnv 用隔离 HER_HOME，并把 read 锁在语料目录。
func ReflectEnv(isolatedHome, corpus string) []string {
	env := stripEnv(os.Environ(), "HER_HOME", "HER_READ_ROOT", "HER_PERMISSION_MODE")
	env = append(env, "HER_PERMISSION_MODE=manual")
	if isolatedHome != "" {
		env = append(env, "HER_HOME="+isolatedHome)
	}
	if corpus != "" {
		env = append(env, "HER_READ_ROOT="+corpus)
	}
	return env
}

// StartReflectExec 拉起只读的 her exec：隔离 HER_HOME，只给 read，不保存会话。
func StartReflectExec(ctx context.Context, bin, dir, isolatedHome, prompt string) (*exec.Cmd, io.ReadCloser, error) {
	cmd := rt.Command(ctx, bin, ReflectArgs(dir, prompt)...)
	cmd.Dir = dir
	cmd.Env = ReflectEnv(isolatedHome, dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return cmd, stdout, nil
}

func stripEnv(env []string, keys ...string) []string {
	drop := map[string]bool{}
	for _, k := range keys {
		drop[k] = true
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && drop[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func copyIfExists(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return nil
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func copyDirIfExists(src, dst string) error {
	st, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !st.IsDir() {
		return nil
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return copyIfExists(path, target)
	})
}

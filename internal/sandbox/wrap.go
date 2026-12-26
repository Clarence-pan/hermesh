package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// profileMu 串行化本进程内的 profile 写入，避免并发探测互相踩临时文件。
var profileMu sync.Mutex

const sandboxExec = "/usr/bin/sandbox-exec"

// Wrap 在沙箱开启且本机支持时，把命令改写成 sandbox-exec -f profile -- bin args。
// 关闭或不支持时原样返回。
func Wrap(bin string, args []string) (string, []string, error) {
	cfg := Current()
	if !cfg.Enabled || !Supported() {
		return bin, args, nil
	}
	if filepath.Base(bin) == "sandbox-exec" {
		return bin, args, nil
	}
	profile, err := writeCurrentProfile()
	if err != nil {
		return "", nil, err
	}
	return wrapWithProfile(bin, args, profile)
}

func wrapWithProfile(bin string, args []string, profile string) (string, []string, error) {
	if bin == "" {
		return "", nil, fmt.Errorf("empty command")
	}
	if !strings.Contains(bin, "/") {
		lp, err := exec.LookPath(bin)
		if err != nil {
			return "", nil, err
		}
		bin = lp
	}
	out := make([]string, 0, 4+len(args))
	out = append(out, "-f", profile, "--", bin)
	out = append(out, args...)
	return sandboxExec, out, nil
}

// CommandLine 拼出将要执行的 sandbox-exec 参数，供测试核对。
func CommandLine(bin string, args []string, profile string) (string, []string) {
	wrappedBin, wrappedArgs, err := wrapWithProfile(bin, args, profile)
	if err != nil {
		return bin, args
	}
	return wrappedBin, wrappedArgs
}

// writeCurrentProfile 在锁内重读 Current，避免旧快照覆盖更新的规则。
func writeCurrentProfile() (string, error) {
	profileMu.Lock()
	defer profileMu.Unlock()
	return writeProfileLocked(Current())
}

func writeProfile(cfg Config) (string, error) {
	profileMu.Lock()
	defer profileMu.Unlock()
	return writeProfileLocked(cfg)
}

func writeProfileLocked(cfg Config) (string, error) {
	home, err := userHome()
	if err != nil {
		return "", err
	}
	text, err := GenerateProfile(cfg, home)
	if err != nil {
		return "", err
	}
	path := ProfilePath()

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// 内容未变则跳过重写，减少探测热路径上的写盘。
	if existing, readErr := os.ReadFile(path); readErr == nil && string(existing) == text {
		return path, nil
	}

	tmp, err := os.CreateTemp(dir, "agents.sb-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if _, err := tmp.Write([]byte(text)); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return "", err
	}
	renamed = true
	return path, nil
}

func userHome() (string, error) {
	if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
		return h, nil
	}
	return os.UserHomeDir()
}

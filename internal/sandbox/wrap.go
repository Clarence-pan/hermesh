package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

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
	profile, err := writeProfile(cfg)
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

func writeProfile(cfg Config) (string, error) {
	home, err := userHome()
	if err != nil {
		return "", err
	}
	text, err := GenerateProfile(cfg, home)
	if err != nil {
		return "", err
	}
	path := ProfilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

func userHome() (string, error) {
	if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
		return h, nil
	}
	return os.UserHomeDir()
}

package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// CheckResult 是一次真实 sandbox-exec 探测的结果。
type CheckResult struct {
	Supported    bool
	Allowed      bool
	Denied       bool
	ExitCode     int
	Detail       string
	ExpandedPath string
	Profile      string
	Op           string
}

// CheckPath 用当前规则生成 profile，再真正调用 sandbox-exec 跑探测进程。
// 即使总开关关闭也可以测规则。非 macOS 返回 Supported=false。
func CheckPath(ctx context.Context, cfg Config, path, op string) (CheckResult, error) {
	op = strings.ToLower(strings.TrimSpace(op))
	if op != "read" && op != "write" {
		return CheckResult{}, fmt.Errorf("op must be read or write")
	}
	home, err := userHome()
	if err != nil {
		return CheckResult{}, err
	}
	expanded, err := ResolveRulePath(path, home)
	if err != nil {
		// 测试路径允许普通绝对路径或 ~，不允许通配。
		expanded, err = expandTestPath(path, home)
		if err != nil {
			return CheckResult{}, err
		}
	}
	if hasGlob(expanded) {
		return CheckResult{}, fmt.Errorf("test path cannot contain wildcards")
	}
	profile, err := GenerateProfile(cfg, home)
	if err != nil {
		return CheckResult{}, err
	}
	out := CheckResult{Supported: Supported(), ExpandedPath: expanded, Profile: profile, Op: op}
	if !out.Supported {
		out.Detail = "sandbox-exec is only available on macOS"
		return out, nil
	}
	dir, err := os.MkdirTemp("", "hermesh-sandbox-test-*")
	if err != nil {
		return CheckResult{}, err
	}
	defer os.RemoveAll(dir)
	prof := filepath.Join(dir, "test.sb")
	if err := os.WriteFile(prof, []byte(profile), 0o600); err != nil {
		return CheckResult{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return CheckResult{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sandboxExec, "-f", prof, "--", exe)
	cmd.Env = append(os.Environ(),
		probeEnv+"=1",
		probeOpEnv+"="+op,
		probePathEnv+"="+expanded,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	detail := strings.TrimSpace(stderr.String())
	if detail == "" {
		detail = strings.TrimSpace(stdout.String())
	}
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			out.Detail = err.Error()
			out.ExitCode = -1
			return out, nil
		}
	}
	out.ExitCode = code
	out.Detail = detail
	switch code {
	case ProbeOK:
		out.Allowed = true
	case ProbeDenied:
		out.Denied = true
		if out.Detail == "" {
			out.Detail = "sandbox denied the operation"
		}
	default:
		if looksDenied(detail) {
			out.Denied = true
		}
	}
	return out, nil
}

func expandTestPath(path, home string) (string, error) {
	exp, err := ExpandHome(path, home)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(exp) {
		return "", fmt.Errorf("path must be absolute or start with ~: %s", path)
	}
	return filepath.Clean(exp), nil
}

func looksDenied(detail string) bool {
	d := strings.ToLower(detail)
	return strings.Contains(d, "operation not permitted") ||
		strings.Contains(d, "permission denied") ||
		strings.Contains(d, "sandbox")
}

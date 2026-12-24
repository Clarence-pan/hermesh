package unsandboxed

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Run 在 hermeshd 进程里、不套 sandbox-exec，执行 /bin/bash -lc。
func Run(ctx context.Context, command, cwd string, timeout time.Duration) Result {
	start := time.Now()
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	if cwd != "" {
		if abs, err := filepath.Abs(cwd); err == nil {
			cwd = abs
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "/bin/bash", "-lc", command)
	cmd.Dir = cwd
	cmd.Env = os.Environ()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := Result{
		Stdout:     clip(stdout.String()),
		Stderr:     clip(stderr.String()),
		DurationMs: time.Since(start).Milliseconds(),
	}
	if runCtx.Err() == context.DeadlineExceeded {
		out.TimedOut = true
		out.ExitCode = 124
		out.Error = "timed out"
		return out
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			out.ExitCode = ee.ExitCode()
			return out
		}
		out.ExitCode = 1
		out.Error = err.Error()
		return out
	}
	return out
}

func clip(s string) string {
	if len(s) <= MaxOutputBytes {
		return s
	}
	cut := s[:MaxOutputBytes]
	for !utf8.ValidString(cut) && len(cut) > 0 {
		cut = cut[:len(cut)-1]
	}
	return cut + "\n[truncated]"
}

// DeniedResult 是用户拒绝或会话结束时回给 Agent 的明确错误。
func DeniedResult(feedback string) Result {
	msg := strings.TrimSpace(feedback)
	if msg == "" {
		msg = "unsandboxed execution denied"
	}
	return Result{Denied: true, ExitCode: 1, Error: msg, Stderr: msg}
}

// FailResult 是校验或鉴权失败。
func FailResult(err error) Result {
	msg := "unsandboxed execution failed"
	if err != nil {
		msg = err.Error()
	}
	return Result{ExitCode: 1, Error: msg, Stderr: msg}
}

// Format 把结果写成 Agent 可读的文本。
func Format(r Result) string {
	var b strings.Builder
	if r.Denied {
		fmt.Fprintf(&b, "denied: %s\n", r.Error)
		return b.String()
	}
	if r.Error != "" && r.Stdout == "" && r.Stderr == "" {
		fmt.Fprintf(&b, "error: %s\n", r.Error)
	}
	if r.Stdout != "" {
		b.WriteString(r.Stdout)
		if !strings.HasSuffix(r.Stdout, "\n") {
			b.WriteByte('\n')
		}
	}
	if r.Stderr != "" {
		b.WriteString(r.Stderr)
		if !strings.HasSuffix(r.Stderr, "\n") {
			b.WriteByte('\n')
		}
	}
	fmt.Fprintf(&b, "exit_code=%d duration_ms=%d", r.ExitCode, r.DurationMs)
	if r.TimedOut {
		b.WriteString(" timed_out=true")
	}
	return b.String()
}

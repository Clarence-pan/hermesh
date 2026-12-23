// Package unsandboxed 是沙箱内 Agent 请求在 hermeshd（沙箱外）执行命令的协议与执行器。
package unsandboxed

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	DefaultTimeout = 120 * time.Second
	MaxTimeout     = 600 * time.Second
	MaxOutputBytes = 1 << 20 // 1 MiB，避免一次命令撑爆会话
	MaxCommandLen  = 32 << 10
	MaxReasonLen   = 4 << 10
)

// Request 是桥上的一次执行请求。
type Request struct {
	Token          string `json:"token"`
	SessionID      string `json:"session_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	Command        string `json:"command"`
	Reason         string `json:"reason"`
	Cwd            string `json:"cwd,omitempty"`
	TimeoutMs      int    `json:"timeout_ms,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// Result 是命令跑完后回给 Agent 的结果。
type Result struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Denied     bool   `json:"denied,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Validate 拒绝空命令、空白 reason，以及越界超时。
func Validate(req Request) error {
	if strings.TrimSpace(req.Command) == "" {
		return fmt.Errorf("command is required")
	}
	if utf8.RuneCountInString(req.Command) > MaxCommandLen {
		return fmt.Errorf("command is too long")
	}
	if strings.TrimSpace(req.Reason) == "" {
		return fmt.Errorf("reason is required")
	}
	if utf8.RuneCountInString(req.Reason) > MaxReasonLen {
		return fmt.Errorf("reason is too long")
	}
	if _, err := Timeout(req); err != nil {
		return err
	}
	return nil
}

// Timeout 把 timeout_ms / timeout_seconds 收成有界时长。
func Timeout(req Request) (time.Duration, error) {
	var d time.Duration
	switch {
	case req.TimeoutMs > 0 && req.TimeoutSeconds > 0:
		return 0, fmt.Errorf("pass timeout_ms or timeout_seconds, not both")
	case req.TimeoutMs > 0:
		d = time.Duration(req.TimeoutMs) * time.Millisecond
	case req.TimeoutSeconds > 0:
		d = time.Duration(req.TimeoutSeconds) * time.Second
	default:
		d = DefaultTimeout
	}
	if d < time.Second {
		d = time.Second
	}
	if d > MaxTimeout {
		return 0, fmt.Errorf("timeout exceeds %s", MaxTimeout)
	}
	return d, nil
}

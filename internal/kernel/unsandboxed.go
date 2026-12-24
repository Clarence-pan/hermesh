package kernel

import (
	"context"
	"errors"
	"strings"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/runtime"
)

// GateUnsandboxed 把一次沙箱外执行交给人工审批。策略、YOLO、AI 自动审批一律跳过。
func (e *Engine) GateUnsandboxed(ctx context.Context, sessionID, command, reason, cwd string) (runtime.ToolGateResult, error) {
	if e == nil {
		return runtime.ToolGateResult{}, errors.New("no engine")
	}
	if strings.TrimSpace(sessionID) == "" {
		return runtime.ToolGateResult{}, errors.New("no session")
	}
	gate := e.makeGate(sessionID, cwd)
	return gate(ctx, runtime.ToolGateRequest{
		Kind: sessionv1.RuntimeRequestKind_RUNTIME_REQUEST_KIND_TOOL_APPROVAL,
		Approval: &sessionv1.ToolApprovalPayload{
			ToolCategory: runtime.UnsandboxedApprovalCategory,
			ToolName:     runtime.UnsandboxedToolName,
			Command:      command,
			TargetPath:   cwd,
			DiffPreview:  cwd,
			Reason:       reason,
		},
	})
}

// SessionForHerConversation 用 Her 会话 id 找到对应的 Hermesh 会话。
func (e *Engine) SessionForHerConversation(conversationID string) string {
	conversationID = strings.TrimSpace(conversationID)
	if e == nil || conversationID == "" {
		return ""
	}
	list, err := e.st.ListSessions("", true, 0)
	if err != nil {
		return ""
	}
	var running, anyMatch string
	for _, s := range list {
		if s.GetActiveProviderSessionId() == "" {
			continue
		}
		ps, err := e.st.GetProviderSession(s.GetActiveProviderSessionId())
		if err != nil || ps == nil {
			continue
		}
		if ps.GetResumeCursor() != conversationID && ps.GetNativeSessionId() != conversationID {
			continue
		}
		anyMatch = s.SessionId
		if s.GetActiveRunId() != "" {
			running = s.SessionId
			break
		}
	}
	if running != "" {
		return running
	}
	return anyMatch
}

// SessionWorkdir 返回会话工作目录，给沙箱外命令当默认 cwd。
func (e *Engine) SessionWorkdir(sessionID string) string {
	sess, err := e.st.Session(sessionID)
	if err != nil || sess == nil {
		return ""
	}
	dir, err := e.resolveWorkdir(sess)
	if err != nil {
		return ""
	}
	return dir
}

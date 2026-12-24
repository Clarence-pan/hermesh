package unsandboxed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// Auth 把 bearer / body token 解析成会话。
type Auth func(token, sessionID, conversationID string) (session string, err error)

// Approve 必须等人点 Allow Once / Deny，不得自动放行。
type Approve func(ctx context.Context, sessionID, command, reason, cwd string) (allowed bool, feedback string, err error)

// Handler 处理 POST /run。
type Handler struct {
	Open    func() bool
	Auth    Auth
	Approve Approve
	Workdir func(sessionID string) string
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, FailResult(errors.New("bad request")))
		return
	}
	if tok := bearer(r.Header.Get("Authorization")); tok != "" && req.Token == "" {
		req.Token = tok
	}
	if h.Open == nil || !h.Open() {
		writeJSON(w, http.StatusForbidden, FailResult(errors.New("unsandboxed execution is disabled")))
		return
	}
	if err := Validate(req); err != nil {
		writeJSON(w, http.StatusBadRequest, FailResult(err))
		return
	}
	if h.Auth == nil {
		writeJSON(w, http.StatusForbidden, FailResult(errors.New("unauthorized")))
		return
	}
	sessionID, err := h.Auth(req.Token, req.SessionID, req.ConversationID)
	if err != nil || sessionID == "" {
		writeJSON(w, http.StatusForbidden, FailResult(errors.New("unauthorized")))
		return
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" && h.Workdir != nil {
		cwd = h.Workdir(sessionID)
	}
	if h.Approve == nil {
		writeJSON(w, http.StatusForbidden, DeniedResult("approval is required"))
		return
	}
	allowed, feedback, err := h.Approve(r.Context(), sessionID, req.Command, req.Reason, cwd)
	if err != nil {
		writeJSON(w, http.StatusOK, DeniedResult(err.Error()))
		return
	}
	if !allowed {
		writeJSON(w, http.StatusOK, DeniedResult(feedback))
		return
	}
	timeout, _ := Timeout(req)
	writeJSON(w, http.StatusOK, Run(r.Context(), req.Command, cwd, timeout))
}

func bearer(h string) string {
	h = strings.TrimSpace(h)
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "encode", http.StatusInternalServerError)
		return
	}
	// 写明长度，避免 chunked，沙箱里的简易 HTTP 客户端才能直接读 body。
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

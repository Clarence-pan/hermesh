package unsandboxed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func postRun(t *testing.T, h Handler, token string, req Request) (int, Result) {
	t.Helper()
	body, _ := json.Marshal(req)
	r := httptest.NewRequest(http.MethodPost, "/run", bytes.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out Result
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func openHandler(approve Approve) Handler {
	return Handler{
		Open: func() bool { return true },
		Auth: func(token, sessionID, conversationID string) (string, error) {
			if token != "good-token" {
				return "", errors.New("unauthorized")
			}
			if sessionID != "" && sessionID != "sess-1" {
				return "", errors.New("unauthorized")
			}
			return "sess-1", nil
		},
		Approve: approve,
		Workdir: func(string) string { return "" },
	}
}

func TestHandlerRejectsWhenDisabled(t *testing.T) {
	h := Handler{Open: func() bool { return false }}
	code, out := postRun(t, h, "good-token", Request{Token: "good-token", Command: "echo hi", Reason: "need host"})
	if code != http.StatusForbidden || !strings.Contains(out.Error, "disabled") {
		t.Fatalf("code=%d out=%+v", code, out)
	}
}

func TestHandlerRejectsMissingOrWrongToken(t *testing.T) {
	h := openHandler(func(context.Context, string, string, string, string) (bool, string, error) {
		t.Fatal("approve must not run for bad auth")
		return false, "", nil
	})
	code, out := postRun(t, h, "", Request{Command: "echo hi", Reason: "need host"})
	if code != http.StatusForbidden || out.Error != "unauthorized" {
		t.Fatalf("missing token: code=%d out=%+v", code, out)
	}
	code, out = postRun(t, h, "wrong", Request{Command: "echo hi", Reason: "need host"})
	if code != http.StatusForbidden || out.Error != "unauthorized" {
		t.Fatalf("wrong token: code=%d out=%+v", code, out)
	}
}

func TestHandlerRejectsEmptyReason(t *testing.T) {
	h := openHandler(func(context.Context, string, string, string, string) (bool, string, error) {
		t.Fatal("approve must not run for invalid args")
		return false, "", nil
	})
	code, out := postRun(t, h, "good-token", Request{Command: "echo hi", Reason: "  "})
	if code != http.StatusBadRequest || !strings.Contains(out.Error, "reason") {
		t.Fatalf("code=%d out=%+v", code, out)
	}
}

func TestHandlerDenyDoesNotExecute(t *testing.T) {
	h := openHandler(func(context.Context, string, string, string, string) (bool, string, error) {
		return false, "owner denied", nil
	})
	// 用一条会写标记的命令：拒绝后文件不得出现。
	marker := filepath.Join(t.TempDir(), "ran")
	code, out := postRun(t, h, "good-token", Request{
		Command: "echo ran > " + marker,
		Reason:  "need host",
		Cwd:     t.TempDir(),
	})
	if code != http.StatusOK || !out.Denied {
		t.Fatalf("code=%d out=%+v", code, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("denied command ran")
	}
}

func TestHandlerAllowExecutesOnHost(t *testing.T) {
	var sawCmd, sawReason, sawCwd string
	h := openHandler(func(_ context.Context, _, command, reason, cwd string) (bool, string, error) {
		sawCmd, sawReason, sawCwd = command, reason, cwd
		return true, "", nil
	})
	code, out := postRun(t, h, "good-token", Request{
		Command: "echo unsandboxed-ok",
		Reason:  "sandbox cannot reach host echo",
	})
	if code != http.StatusOK || out.Denied || out.ExitCode != 0 {
		t.Fatalf("code=%d out=%+v", code, out)
	}
	if !strings.Contains(out.Stdout, "unsandboxed-ok") {
		t.Fatalf("stdout %q", out.Stdout)
	}
	if sawCmd != "echo unsandboxed-ok" || sawReason == "" {
		t.Fatalf("approve saw cmd=%q reason=%q cwd=%q", sawCmd, sawReason, sawCwd)
	}
}

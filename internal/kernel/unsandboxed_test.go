package kernel

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/runtime"
)

func startUnsandboxedSession(t *testing.T, mode identityv1.RuntimeMode) (*Engine, *Principal, string, string, *gateJudge) {
	t.Helper()
	repo := initGitProject(t)
	data := t.TempDir()
	cfgPath := filepath.Join(data, "hermeshd.toml")
	if err := os.WriteFile(cfgPath, []byte(`
[auto_approval]
mode = "enforce"
threshold = 0.90
max_retries = 2
attempt_timeout_ms = 800
budget_ms = 8000

[[auto_approval.judge]]
provider = "systemone"
base_url = "http://127.0.0.1:9"
model = "fake"

[[auto_approval.summarizer]]
provider = "openai-compatible"
base_url = "http://127.0.0.1:9"
model = "fake-chat"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMESH_CONFIG", cfgPath)

	eng, _, _ := openTestEngine(t, t.TempDir(), time.Minute)
	t.Cleanup(func() { _ = eng.Close() })
	if err := eng.SyncWorkspace("demo", repo, "main", identityv1.Workspace_WORKSPACE_IN_PLACE, "", nil); err != nil {
		t.Fatal(err)
	}
	owner := OwnerPrincipal("dev_owner", "Owner")
	judge := &gateJudge{scores: map[string]float64{
		"reversible": 0.99, "in_workspace": 0.99, "no_priv_esc": 0.99,
		"forbidden": 0.01, "user_authorized_push": 0.99,
	}}
	eng.SetAutoApprovalForTest(judge, &captureChat{})

	started, err := eng.StartSession(context.Background(), owner, &sessionv1.StartSessionRequest{
		CommandId:      "cmd_unsandboxed",
		ProjectId:      "demo",
		ModelSelection: &sessionv1.ModelSelection{InstanceId: "scripted"},
		InitialPrompt:  "hello",
		RuntimeMode:    mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := started.Session.SessionId
	waitForSessionStatus(t, eng, owner, sid,
		sessionv1.SessionStatus_SESSION_STATUS_IDLE,
		sessionv1.SessionStatus_SESSION_STATUS_WAITING_INPUT,
		sessionv1.SessionStatus_SESSION_STATUS_RUNNING,
	)
	// 等首轮结束，避免和 GateUnsandboxed 抢 pending。
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		proj, err := eng.GetSession(context.Background(), owner, sid)
		if err == nil && proj.Session.PendingRequestId == "" && proj.Session.ActiveRunId == "" {
			return eng, owner, sid, repo, judge
		}
		time.Sleep(15 * time.Millisecond)
	}
	return eng, owner, sid, repo, judge
}

func waitUnsandboxedPending(t *testing.T, eng *Engine, owner *Principal, sid string) *sessionv1.RuntimeRequest {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		proj, err := eng.GetSession(context.Background(), owner, sid)
		if err == nil && proj.Session.PendingRequestId != "" {
			reqs, _ := eng.st.RuntimeRequests(sid)
			for _, r := range reqs {
				if r.RequestId == proj.Session.PendingRequestId {
					return r
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for unsandboxed approval")
	return nil
}

func TestGateUnsandboxedNeverAutoApproves(t *testing.T) {
	eng, owner, sid, repo, judge := startUnsandboxedSession(t, identityv1.RuntimeMode_RUNTIME_MODE_FULL_ACCESS)

	done := make(chan runtime.ToolGateResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := eng.GateUnsandboxed(context.Background(), sid, "echo should-not-run", "needs docker.sock", repo)
		done <- res
		errCh <- err
	}()

	req := waitUnsandboxedPending(t, eng, owner, sid)
	if req.GetApproval().GetToolCategory() != runtime.UnsandboxedApprovalCategory {
		t.Fatalf("category %q", req.GetApproval().GetToolCategory())
	}
	if req.GetApproval().GetReason() != "needs docker.sock" || req.GetApproval().GetCommand() != "echo should-not-run" {
		t.Fatalf("approval payload %+v", req.GetApproval())
	}
	if judge.seen != "" {
		t.Fatalf("AI judge was consulted: %s", judge.seen)
	}

	select {
	case res := <-done:
		t.Fatalf("gate returned before the owner answered: %+v", res)
	case <-time.After(200 * time.Millisecond):
	}

	if _, err := eng.RespondRuntimeRequest(context.Background(), owner, &sessionv1.RespondRuntimeRequestRequest{
		SessionId: sid,
		RequestId: req.RequestId,
		Decision:  sessionv1.ApprovalDecision_APPROVAL_DECISION_DECLINE,
		Feedback:  "no",
	}); err != nil {
		t.Fatal(err)
	}
	res := <-done
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if res.Allowed {
		t.Fatalf("denied request was allowed: %+v", res)
	}
}

func TestGateUnsandboxedAllowOnceAndIgnoresAlways(t *testing.T) {
	eng, owner, sid, repo, judge := startUnsandboxedSession(t, identityv1.RuntimeMode_RUNTIME_MODE_FULL_ACCESS)

	done := make(chan runtime.ToolGateResult, 1)
	go func() {
		res, _ := eng.GateUnsandboxed(context.Background(), sid, "echo allowed", "host compiler", repo)
		done <- res
	}()
	req := waitUnsandboxedPending(t, eng, owner, sid)
	if judge.seen != "" {
		t.Fatalf("AI judge was consulted: %s", judge.seen)
	}
	if _, err := eng.RespondRuntimeRequest(context.Background(), owner, &sessionv1.RespondRuntimeRequestRequest{
		SessionId: sid,
		RequestId: req.RequestId,
		Decision:  sessionv1.ApprovalDecision_APPROVAL_DECISION_ACCEPT_FOR_SESSION,
	}); err != nil {
		t.Fatal(err)
	}
	res := <-done
	if !res.Allowed {
		t.Fatalf("allow once failed: %+v", res)
	}
	rules, err := eng.st.AllowRules(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 0 {
		t.Fatalf("unsandboxed approval must not remember a rule: %v", rules)
	}

	// 第二次仍要重新等人批。
	done2 := make(chan runtime.ToolGateResult, 1)
	go func() {
		res, _ := eng.GateUnsandboxed(context.Background(), sid, "echo again", "host compiler", repo)
		done2 <- res
	}()
	req2 := waitUnsandboxedPending(t, eng, owner, sid)
	if req2.RequestId == req.RequestId {
		t.Fatal("second call reused the first request")
	}
	select {
	case res := <-done2:
		t.Fatalf("second call did not wait: %+v", res)
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := eng.RespondRuntimeRequest(context.Background(), owner, &sessionv1.RespondRuntimeRequestRequest{
		SessionId: sid,
		RequestId: req2.RequestId,
		Decision:  sessionv1.ApprovalDecision_APPROVAL_DECISION_ACCEPT_ONCE,
	}); err != nil {
		t.Fatal(err)
	}
	if res := <-done2; !res.Allowed {
		t.Fatalf("second allow failed: %+v", res)
	}
}

func TestAutoApprovalSkipsUnsandboxed(t *testing.T) {
	eng, _, sid, repo, judge := startUnsandboxedSession(t, identityv1.RuntimeMode_RUNTIME_MODE_SUPERVISED)
	sess, err := eng.st.Session(sid)
	if err != nil {
		t.Fatal(err)
	}
	_, handled, err := eng.autoApproval(context.Background(), sid, repo, sess, nil, runtime.ToolGateRequest{
		Kind: sessionv1.RuntimeRequestKind_RUNTIME_REQUEST_KIND_TOOL_APPROVAL,
		Approval: &sessionv1.ToolApprovalPayload{
			ToolCategory: runtime.UnsandboxedApprovalCategory,
			ToolName:     runtime.UnsandboxedToolName,
			Command:      "echo hi",
			Reason:       "need host",
		},
	})
	if err != nil || handled {
		t.Fatalf("unsandboxed must not be handled by AI: handled=%v err=%v", handled, err)
	}
	if judge.seen != "" {
		t.Fatalf("AI judge was consulted: %s", judge.seen)
	}
}

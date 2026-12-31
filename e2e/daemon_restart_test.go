package e2e

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	localv1 "github.com/hermeshai/hermesh/gen/go/hermesh/local/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
)

// TestDaemonRestartGoesOn: hermeshd is killed in the middle of turns (SIGKILL, as in an abrupt
// restart or crash). Once it is back, each turn goes on by itself in the agent's own session:
//  1. A CLI waiting on one keeps waiting and gets the turn's result.
//  2. What was steered into one is not lost, and what was queued behind it follows.
//  3. One whose worktree git was still checking out gets it whole.
//  4. One its owner had stopped, but whose agent had not ended yet, does not go on.
//
// One its owner stops together with hermeshd (StopSessions, as the app does) does not go on either.
func TestDaemonRestartGoesOn(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "scripts.json")
	scripts := func(m map[string]string) { // what the agent does on a message that ends in the key
		b, _ := json.Marshal(m)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scripts(map[string]string{"wait for it": "chatter 120s", "work on it": "say half done\nhang", "take your time": "exec sleep 30"})
	w := newOwnerMac(t, []string{"HERMESH_FAKE_PROVIDERS=1", "HERMESH_FAKE_SCRIPTS=" + path}, &localv1.GrantSpec{})

	s1, r := w.startSession(time.Minute, "--agent", "claude", "--wait", "--prompt", "say init1")
	if r.code != 0 || s1.Status != "idle" || s1.Ref == "" {
		t.Fatalf("start s1: %+v", r)
	}
	waiter := start2(t, w, "session", "send", s1.SessionID, "--wait", "--message", "wait for it")
	eventually(t, 30*time.Second, "s1 turn running", func() bool { return w.get(s1.SessionID).Status == "running" })

	s2, r := w.startSession(time.Minute, "--agent", "claude", "--prompt", "work on it")
	if r.code != 0 {
		t.Fatalf("start s2: %+v", r)
	}
	projection := func() *sessionv1.SessionProjection {
		g, err := w.app.sessions.GetSession(ctx, &sessionv1.GetSessionRequest{SessionId: s2.SessionID})
		if err != nil {
			return nil
		}
		return g.GetProjection()
	}
	says := func(text string) bool {
		return slices.ContainsFunc(projection().GetItems(), func(it *sessionv1.TurnItem) bool {
			return it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_ASSISTANT_MESSAGE && strings.Contains(it.Text, text)
		})
	}
	eventually(t, 30*time.Second, "s2 emitted initial output", func() bool { return says("half done") })
	for text, intent := range map[string]sessionv1.DispatchIntent{
		"and mind the tests": sessionv1.DispatchIntent_DISPATCH_INTENT_STEER,
		"say queued_behind":  sessionv1.DispatchIntent_DISPATCH_INTENT_QUEUE,
	} {
		if _, err := w.app.sessions.DispatchMessage(ctx, &sessionv1.DispatchMessageRequest{SessionId: s2.SessionID, Text: text, Intent: intent}); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
	eventually(t, 10*time.Second, "only the queued message waits", func() bool { return projection().GetSession().GetQueuedRunCount() == 1 })

	s4, r := w.startSession(time.Minute, "--agent", "claude", "--prompt", "take your time")
	if r.code != 0 {
		t.Fatalf("start s4: %+v", r)
	}
	lastTurn := func(sessionID string) *sessionv1.Run {
		g, err := w.app.sessions.GetSession(ctx, &sessionv1.GetSessionRequest{SessionId: sessionID})
		if runs := g.GetProjection().GetRuns(); err == nil && len(runs) > 0 {
			return runs[len(runs)-1]
		}
		return nil
	}
	eventually(t, 30*time.Second, "s4's agent has the turn", func() bool { return lastTurn(s4.SessionID).GetProviderSessionId() != "" })

	checkingOut := filepath.Join(w.tmp, "checking-out")
	gitRepoAt(t, w.repo, map[string]string{".gitattributes": "last.txt filter=slow\n", "last.txt": "last\n"})
	gitOut(t, w.repo, "config", "filter.slow.smudge", "touch '"+filepath.ToSlash(checkingOut)+"'; sleep 5")
	s3, r := w.startSession(time.Minute, "--agent", "claude", "--prompt", "say in place")
	if r.code != 0 {
		t.Fatalf("start s3: %+v", r)
	}
	eventually(t, 30*time.Second, "git at s3's worktree", func() bool { _, err := os.Stat(checkingOut); return err == nil })
	gitOut(t, w.repo, "config", "filter.slow.smudge", "cat")
	cutOff := time.Now()

	// Abruptly kill -9 hermeshd and bring it back!
	scripts(map[string]string{"wait for it": "resumed", "and mind the tests": "echo-prompt\nsay all done\nenv HERMESH_TOOLS_SOCKET", "take your time": "say it went on"})
	if r := w.cli(time.Minute, "session", "interrupt", s4.SessionID); r.code != 0 || lastTurn(s4.SessionID).GetStatus() != sessionv1.RunStatus_RUN_STATUS_RUNNING {
		t.Fatalf("stop s4: %+v, its turn: %v", r, lastTurn(s4.SessionID))
	}
	w.restartOwner(true)

	if c := waiter.wait(t, 2*time.Minute); c != 0 || !strings.Contains(waiter.output(), "resumed: "+s1.Ref) {
		t.Fatalf("waiting CLI exited %d (want 0, and the turn's result in %s):\n%s", c, s1.Ref, waiter.output())
	}
	eventually(t, 30*time.Second, "s2 went on and ran what was queued", func() bool {
		g := w.get(s2.SessionID)
		return g.Status == "idle" && strings.Contains(g.Result, "queued_behind")
	})
	eventually(t, 30*time.Second, "s3 went on", func() bool { return w.get(s3.SessionID).Status != "running" })
	if g := w.get(s3.SessionID); g.Status != "idle" || !strings.Contains(g.Result, "in place") {
		t.Errorf("s3: %+v, %+v", g, g.LastFailure)
	}
	if g, turn := w.get(s4.SessionID), lastTurn(s4.SessionID); g.Status != "idle" || turn.GetStatus() != sessionv1.RunStatus_RUN_STATUS_INTERRUPTED || turn.GetInterruptedBy() == nil {
		t.Errorf("s4, stopped: %+v, its turn: %v", g, turn)
	}
	// The git that hermeshd left at it would delete the worktree as it fails, were it still there.
	time.Sleep(time.Until(cutOff.Add(6 * time.Second)))
	if left := gitOut(t, w.worktree(s3.SessionID), "status", "--porcelain"); left != "" {
		t.Errorf("s3's worktree is not whole:\n%s", left)
	}
	p := projection()
	if len(p.Runs) != 2 || p.Runs[0].Status != sessionv1.RunStatus_RUN_STATUS_COMPLETED {
		t.Fatalf("s2 runs: %v", p.Runs)
	}
	tools := "HERMESH_TOOLS_SOCKET=" + filepath.VolumeName(path) + string(filepath.Separator) // the agent has them again
	for _, want := range []string{"half done", "[Hermesh] Hermesh restarted", "work on it\n\nand mind the tests", "all done", tools} {
		if !says(want) {
			t.Errorf("s2 lacks %q: %v", want, p.Items)
		}
	}

	s5, r := w.startSession(time.Minute, "--agent", "claude", "--prompt", "exec sleep 30")
	if r.code != 0 {
		t.Fatalf("start s5: %+v", r)
	}
	eventually(t, 30*time.Second, "s5's agent has the turn", func() bool { return lastTurn(s5.SessionID).GetProviderSessionId() != "" })
	if _, err := w.app.client.StopSessions(ctx, &localv1.StopSessionsRequest{}); err != nil {
		t.Fatal(err)
	}
	stopped := func(when string) {
		t.Helper()
		if g, turn := w.get(s5.SessionID), lastTurn(s5.SessionID); g.Status != "idle" || turn.GetStatus() != sessionv1.RunStatus_RUN_STATUS_INTERRUPTED || turn.GetInterruptedBy() == nil {
			t.Errorf("s5, %s: %+v, its turn: %v", when, g, turn)
		}
	}
	stopped("stopped with hermeshd")
	w.restartOwner(false)
	stopped("once hermeshd is back")
}

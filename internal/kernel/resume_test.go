package kernel

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel/vcs"
	"github.com/hermeshai/hermesh/internal/runtime"
	"github.com/hermeshai/hermesh/internal/runtime/scripted"
)

// agentScripts returns what sets the scripted agent's scripts: what it does on a message that
// ends in a key. Set again between two engines, the same message does something else.
func agentScripts(t *testing.T) func(map[string]string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scripts.json")
	t.Setenv("HERMESH_FAKE_SCRIPTS", path)
	return func(scripts map[string]string) {
		t.Helper()
		b, _ := json.Marshal(scripts)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func startTurn(t *testing.T, eng *Engine, req *sessionv1.StartSessionRequest) *sessionv1.Session {
	t.Helper()
	res, err := eng.StartSession(context.Background(), OwnerPrincipal("dev_owner", "Owner"), req)
	if err != nil {
		t.Fatal(err)
	}
	return res.Session
}

func send(t *testing.T, eng *Engine, sessionID, text string, intent sessionv1.DispatchIntent) *sessionv1.DispatchMessageResponse {
	t.Helper()
	res, err := eng.DispatchMessage(context.Background(), OwnerPrincipal("dev_owner", "Owner"), &sessionv1.DispatchMessageRequest{
		SessionId: sessionID, Text: text, Intent: intent,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func session(t *testing.T, eng *Engine, sessionID string) *sessionv1.SessionProjection {
	t.Helper()
	p, err := eng.GetSession(context.Background(), OwnerPrincipal("dev_owner", "Owner"), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func settled(t *testing.T, eng *Engine, sessionID string, want sessionv1.SessionStatus) *sessionv1.SessionProjection {
	t.Helper()
	return waitForSessionStatus(t, eng, OwnerPrincipal("dev_owner", "Owner"), sessionID, want)
}

func run(p *sessionv1.SessionProjection, runID string) *sessionv1.Run {
	for _, r := range p.Runs {
		if r.RunId == runID {
			return r
		}
	}
	return nil
}

// replies are the agent's messages in a run, in their order.
func replies(p *sessionv1.SessionProjection, runID string) []string {
	var out []string
	for _, it := range p.Items {
		if it.RunId == runID && it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_ASSISTANT_MESSAGE {
			out = append(out, it.Text)
		}
	}
	return out
}

func restartNotices(p *sessionv1.SessionProjection) int {
	n := 0
	for _, it := range p.Items {
		if it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_SYSTEM_NOTICE && it.Code == "hermesh_restarted" {
			n++
		}
	}
	return n
}

func waitForReply(t *testing.T, eng *Engine, sessionID, want string) {
	t.Helper()
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		p := session(t, eng, sessionID)
		if slices.ContainsFunc(replies(p, p.Session.ActiveRunId), func(s string) bool { return strings.Contains(s, want) }) {
			return
		}
	}
	t.Fatalf("the agent never said %q: %v", want, session(t, eng, sessionID).Items)
}

// hermeshd ends in the middle of a turn: once it is back, the turn goes on by itself, in the same
// run and the agent's own conversation, and what waits behind it follows.
func TestRestartGoesOnWithRunningTurn(t *testing.T) {
	scripts := agentScripts(t)
	scripts(map[string]string{"build it": "say before the restart\nshell make|built\nhang"})
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	sess := startTurn(t, eng1, &sessionv1.StartSessionRequest{
		InitialPrompt: "build it", RuntimeMode: identityv1.RuntimeMode_RUNTIME_MODE_FULL_ACCESS,
	})
	sid, runID := sess.SessionId, sess.ActiveRunId
	waitForReply(t, eng1, sid, "before the restart")
	send(t, eng1, sid, "and test it", sessionv1.DispatchIntent_DISPATCH_INTENT_STEER)
	queued := send(t, eng1, sid, "say what was queued", sessionv1.DispatchIntent_DISPATCH_INTENT_QUEUE)
	native := session(t, eng1, sid).ProviderSessions[0].ResumeCursor
	_ = eng1.Close()

	// Opened for something else first (a hermeshd command does), which must leave it as it is.
	again, drv, _ := openTestEngine(t, dataDir, time.Minute)
	_ = again.Close()
	if drv.StartCount() != 0 {
		t.Fatal("opening the sessions started an agent")
	}

	scripts(map[string]string{"and test it": "echo-prompt\nshell make test|passed\nsay after the restart"})
	eng2, drv, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	p := session(t, eng2, sid)
	if p.Session.Status != sessionv1.SessionStatus_SESSION_STATUS_RUNNING || p.Session.ActiveRunId != runID || p.Session.QueueHeld || run(p, runID).Status != sessionv1.RunStatus_RUN_STATUS_RUNNING {
		t.Fatalf("before the turn goes on: %v, held=%v, run %v", p.Session.Status, p.Session.QueueHeld, run(p, runID).Status)
	}

	if err := eng2.Wake(context.Background(), sid); err != nil || drv.StartCount() != 0 {
		t.Fatalf("woken before the turn goes on: %v, %d agents started", err, drv.StartCount())
	}

	eng2.ResumeInterrupted()
	p = settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	if len(p.Runs) != 2 || p.Runs[0].RunId != runID || p.Runs[1].RunId != queued.Run.RunId {
		t.Fatalf("runs: %v", p.Runs)
	}
	for _, r := range p.Runs {
		if r.Status != sessionv1.RunStatus_RUN_STATUS_COMPLETED {
			t.Fatalf("run %d: %v %s", r.Ordinal, r.Status, r.ErrorMessage)
		}
	}
	if got := drv.StartSpecs()[0].ResumeCursor; native == "" || got != native {
		t.Fatalf("the agent resumed %q, want its own conversation %q", got, native)
	}
	said := replies(p, runID)
	if len(said) != 2 || said[0] != "before the restart" || !strings.HasSuffix(said[1], "after the restart") {
		t.Fatalf("the turn's replies: %q", said)
	}
	if !strings.HasPrefix(said[1], "[Hermesh] Hermesh restarted") || !strings.Contains(said[1], "build it\n\nand test it") {
		t.Fatalf("the agent was told: %q", said[1])
	}
	if got := replies(p, queued.Run.RunId); !slices.Equal(got, []string{"what was queued"}) {
		t.Fatalf("the queued message's reply: %q", got)
	}
	var commands []string
	for _, it := range p.Items {
		if it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_COMMAND_EXECUTION {
			commands = append(commands, it.Command)
		}
	}
	if !slices.Equal(commands, []string{"make", "make test"}) {
		t.Fatalf("commands: %q", commands)
	}
	if n := restartNotices(p); n != 1 {
		t.Fatalf("%d notices of the restart, want 1", n)
	}
}

// stuckDriver's agents never start while stuck is set.
type stuckDriver struct {
	*scripted.Driver
	stuck atomic.Bool
}

func (d *stuckDriver) StartSession(ctx context.Context, spec runtime.StartSpec) (runtime.Session, error) {
	if d.stuck.Load() {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return d.Driver.StartSession(ctx, spec)
}

// A turn whose agent had not got it yet starts as it was asked.
func TestRestartBeforeTheAgentHadTheTurn(t *testing.T) {
	dataDir := t.TempDir()
	open := func(drv runtime.Driver) *Engine {
		eng, err := Open(Config{DataDir: dataDir, MachineID: "m_test", Drivers: map[string]runtime.Driver{"scripted": drv}, IncludeScripted: true, IdleTTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		return eng
	}
	stuck := &stuckDriver{Driver: scripted.NewDriver()}
	eng1 := open(stuck)
	fresh := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "say first"}).SessionId
	settled(t, eng1, fresh, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	stuck.stuck.Store(true)
	send(t, eng1, fresh, "echo-prompt", sessionv1.DispatchIntent_DISPATCH_INTENT_FRESH_CONTEXT)
	first := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "echo-prompt"}).SessionId
	time.Sleep(200 * time.Millisecond)
	for range 20_000 { // the turns hear of hermeshd's end a moment after the agents that start for them
		context.AfterFunc(eng1.bgCtx, func() {})
	}
	_ = eng1.Close()

	drv := scripted.NewDriver()
	eng2 := open(drv)
	defer eng2.Close()
	eng2.ResumeInterrupted()
	for _, sid := range []string{fresh, first} {
		p := settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
		last := p.Runs[len(p.Runs)-1]
		if got := replies(p, last.RunId); last.Status != sessionv1.RunStatus_RUN_STATUS_COMPLETED || !slices.Equal(got, []string{"echo-prompt"}) {
			t.Fatalf("run %v, the agent was told %q", last.Status, got)
		}
	}
	for _, spec := range drv.StartSpecs() {
		if spec.ResumeCursor != "" {
			t.Fatalf("resumed %q, want an empty context", spec.ResumeCursor)
		}
	}
}

// The owner's own `! command` never runs a second time.
func TestRestartNeverRunsOwnersCommandAgain(t *testing.T) {
	if stdruntime.GOOS == "windows" {
		t.Skip("uses POSIX sh syntax in test command")
	}
	scripts := agentScripts(t)
	const review = "Review this command result in the context of the task and continue."
	scripts(map[string]string{review: "say reviewing\nhang"})
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	ran := filepath.Join(t.TempDir(), "ran")
	cut := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "! echo cut >> " + ran + " && sleep 30"}).SessionId
	done := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "! echo done >> " + ran}).SessionId
	waitForReply(t, eng1, done, "reviewing")
	for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(15 * time.Millisecond) {
		if b, _ := os.ReadFile(ran); strings.Count(string(b), "\n") == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the commands never ran")
		}
	}
	_ = eng1.Close()

	scripts(map[string]string{})
	eng2, _, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	eng2.ResumeInterrupted()
	// The agent was at what the command had shown: it goes on with that.
	p := settled(t, eng2, done, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	if got := replies(p, p.Runs[0].RunId); len(got) != 2 || !strings.Contains(got[1], "[Hermesh] Hermesh restarted") || strings.Contains(got[1], "echo done") {
		t.Fatalf("after the finished command: %q", got)
	}
	// One cut off as it ran is left to the owner, who knows what it does.
	if p := settled(t, eng2, cut, sessionv1.SessionStatus_SESSION_STATUS_CRASHED); p.Runs[0].ErrorCode != "daemon_restarted" {
		t.Fatalf("the command cut off: %+v", p.Runs[0])
	}
	if b, _ := os.ReadFile(ran); strings.Count(string(b), "\n") != 2 {
		t.Fatalf("the commands ran again:\n%s", b)
	}
}

// An approval asked for is the old agent's: it lapses, and the agent asks again as it goes on.
func TestRestartDropsApprovalAndGoesOn(t *testing.T) {
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	sess := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "shell make deploy|deployed", RuntimeMode: identityv1.RuntimeMode_RUNTIME_MODE_SUPERVISED})
	sid, runID := sess.SessionId, sess.ActiveRunId
	old := settled(t, eng1, sid, sessionv1.SessionStatus_SESSION_STATUS_WAITING_INPUT).Session.PendingRequestId
	_ = eng1.Close()

	eng2, _, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	p := session(t, eng2, sid)
	if p.Session.Status != sessionv1.SessionStatus_SESSION_STATUS_RUNNING || p.Session.PendingRequestId != "" || p.Requests[0].Status != sessionv1.RuntimeRequestStatus_RUNTIME_REQUEST_STATUS_EXPIRED {
		t.Fatalf("before the turn goes on: %v, pending %q, request %v", p.Session.Status, p.Session.PendingRequestId, p.Requests[0].Status)
	}
	eng2.ResumeInterrupted()
	p = settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_WAITING_INPUT)
	if p.Session.ActiveRunId != runID || p.Session.PendingRequestId == old {
		t.Fatalf("run %q (want %q) waits for %q", p.Session.ActiveRunId, runID, p.Session.PendingRequestId)
	}
	if _, err := eng2.RespondRuntimeRequest(context.Background(), OwnerPrincipal("dev_owner", "Owner"), &sessionv1.RespondRuntimeRequestRequest{
		SessionId: sid, RequestId: p.Session.PendingRequestId, Decision: sessionv1.ApprovalDecision_APPROVAL_DECISION_ACCEPT_ONCE,
	}); err != nil {
		t.Fatal(err)
	}
	if p := settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE); p.Runs[0].Status != sessionv1.RunStatus_RUN_STATUS_COMPLETED {
		t.Fatalf("the run: %+v", p.Runs[0])
	}
}

// An agent that cannot resume its conversation is told of the turn so far, and of the turns before
// it, unless the owner had asked for an empty context.
func TestRestartTellsAnAgentWithoutResume(t *testing.T) {
	scripts := agentScripts(t)
	scripts(map[string]string{"build it": "say half of it is built\nhang"})
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	intents := []sessionv1.DispatchIntent{sessionv1.DispatchIntent_DISPATCH_INTENT_AUTO, sessionv1.DispatchIntent_DISPATCH_INTENT_FRESH_CONTEXT}
	var sids []string
	for _, intent := range intents {
		sid := startTurn(t, eng1, &sessionv1.StartSessionRequest{
			InitialPrompt: "say it is planned", ModelSelection: &sessionv1.ModelSelection{InstanceId: "alt-agent"},
		}).SessionId
		settled(t, eng1, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
		send(t, eng1, sid, "build it", intent)
		waitForReply(t, eng1, sid, "half of it is built")
		sids = append(sids, sid)
	}
	_ = eng1.Close()

	scripts(map[string]string{"build it": "echo-prompt"})
	eng2, _, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	eng2.ResumeInterrupted()
	for i, sid := range sids {
		p := settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
		said := replies(p, p.Runs[len(p.Runs)-1].RunId)
		if len(said) != 2 {
			t.Fatalf("%v: the turn's replies: %q", intents[i], said)
		}
		told, note, ok := strings.Cut(said[1], "[Hermesh] Hermesh restarted")
		if !ok || !strings.Contains(told, "half of it is built") || !strings.Contains(note, "build it") {
			t.Errorf("%v: the agent was told: %q", intents[i], said[1])
		}
		if fresh := i == 1; strings.Contains(told, "it is planned") == fresh {
			t.Errorf("%v: of the turns before, the agent was told: %q", intents[i], told)
		}
	}
}

// The agent changed branches in the project's own folder: the turn goes on there.
func TestRestartKeepsTheAgentsBranch(t *testing.T) {
	scripts := agentScripts(t)
	scripts(map[string]string{"fix it": "exec git checkout -q -b fix\nsay on it\nhang"})
	dataDir := t.TempDir()
	drivers := func() map[string]runtime.Driver { return map[string]runtime.Driver{"scripted": scripted.NewDriver()} }
	eng1, _, repo := openLivenessTestEngine(t, Config{DataDir: dataDir, Drivers: drivers(), IncludeScripted: true})
	sid := startTurn(t, eng1, &sessionv1.StartSessionRequest{ProjectId: "repo", InitialPrompt: "fix it", RuntimeMode: identityv1.RuntimeMode_RUNTIME_MODE_FULL_ACCESS}).SessionId
	waitForReply(t, eng1, sid, "on it")
	_ = eng1.Close()

	scripts(map[string]string{"fix it": "say done"})
	eng2, err := Open(Config{DataDir: dataDir, MachineID: "m_test", Drivers: drivers(), IncludeScripted: true, IdleTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer eng2.Close()
	eng2.ResumeInterrupted()
	settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	if b := vcs.CurrentBranch(context.Background(), repo); b != "fix" {
		t.Fatalf("the turn went on on branch %q, want the agent's own", b)
	}
}

// A computer that shuts down ends the agents before hermeshd hears of it: their turns go on later.
func TestShutdownIsNoCrash(t *testing.T) {
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	reports := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "say on it\nsleep 200ms\ncrash"}).SessionId
	ends := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "say on it\nhang"}).SessionId
	waitForReply(t, eng1, reports, "on it")
	waitForReply(t, eng1, ends, "on it")
	_ = eng1.sup.Get(session(t, eng1, ends).Session.ActiveProviderSessionId).Session.Close()
	time.Sleep(300 * time.Millisecond)
	eng1.Stopping()
	_ = eng1.Close()

	eng2, _, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	for _, sid := range []string{reports, ends} {
		if s := session(t, eng2, sid).Session; s.Status != sessionv1.SessionStatus_SESSION_STATUS_RUNNING {
			t.Errorf("after the restart: %v (%s)", s.Status, s.Error)
		}
	}
}

// Stopped before it went on, the turn is stopped.
func TestRestartThenStopped(t *testing.T) {
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	sid := startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: "say on it\nhang"}).SessionId
	waitForReply(t, eng1, sid, "on it")
	_ = eng1.Close()

	eng2, drv, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	if _, err := eng2.InterruptSession(context.Background(), OwnerPrincipal("dev_owner", "Owner"), &sessionv1.InterruptSessionRequest{SessionId: sid}); err != nil {
		t.Fatal(err)
	}
	eng2.ResumeInterrupted()
	p := settled(t, eng2, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	if r := p.Runs[0]; r.Status != sessionv1.RunStatus_RUN_STATUS_INTERRUPTED || r.InterruptedBy.GetKind() != sessionv1.ActorKind_ACTOR_KIND_OWNER {
		t.Fatalf("the run: %+v", r)
	}
	if n := drv.StartCount(); n != 0 {
		t.Fatalf("%d agents started", n)
	}
}

// deafDriver's agents take no notice of a stop: hermeshd ends before they would.
type deafDriver struct{ *scripted.Driver }

type deafSession struct{ runtime.Session }

func (deafSession) Interrupt(context.Context) error { return nil }

func (d deafDriver) StartSession(ctx context.Context, spec runtime.StartSpec) (runtime.Session, error) {
	gate := spec.Gate
	spec.Gate = func(ctx context.Context, req runtime.ToolGateRequest) (runtime.ToolGateResult, error) {
		res, err := gate(ctx, req)
		if res.CancelTurn {
			<-ctx.Done()
		}
		return res, err
	}
	s, err := d.Driver.StartSession(ctx, spec)
	return deafSession{s}, err
}

// A turn someone stopped does not go on, not even when hermeshd ended before the agent did. What
// waits behind it follows, as after any stop.
func TestRestartKeepsAStop(t *testing.T) {
	dataDir := t.TempDir()
	open := func(dataDir string, drv runtime.Driver) *Engine {
		eng, err := Open(Config{DataDir: dataDir, MachineID: "m_test", Drivers: map[string]runtime.Driver{"scripted": drv}, IncludeScripted: true, IdleTTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		return eng
	}
	deaf := scripted.NewDriver()
	deaf.DisableSteer = true // a message sent now stops the turn
	eng1 := open(dataDir, deafDriver{deaf})
	begin := func(prompt string) *sessionv1.Session {
		return startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: prompt})
	}
	busy := func() *sessionv1.Session {
		s := begin("say on it\nhang")
		waitForReply(t, eng1, s.SessionId, "on it")
		return s
	}
	stop := func(s *sessionv1.Session) {
		t.Helper()
		if _, err := eng1.InterruptSession(context.Background(), OwnerPrincipal("dev_owner", "Owner"), &sessionv1.InterruptSessionRequest{SessionId: s.SessionId}); err != nil {
			t.Fatal(err)
		}
	}
	type stoppedTurn struct {
		*sessionv1.Session
		next string // what the agent says to the message behind it
		left string // the data folder as a power cut right after the stop leaves it
	}
	var turns []stoppedTurn
	stopped := func(s *sessionv1.Session, next string) {
		t.Helper()
		// The log beside the database, with what was written last, is on the disk only now and then.
		b, err := os.ReadFile(filepath.Join(dataDir, "sessions.db"))
		left := t.TempDir()
		if err == nil {
			err = os.WriteFile(filepath.Join(left, "sessions.db"), b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		turns = append(turns, stoppedTurn{s, next, left})
	}

	alone := busy()
	stop(alone)
	stopped(alone, "")

	asks := begin("ask Color|Which one?|red,blue")
	settled(t, eng1, asks.SessionId, sessionv1.SessionStatus_SESSION_STATUS_WAITING_INPUT)
	stop(asks)
	stopped(asks, "")

	queue := busy()
	send(t, eng1, queue.SessionId, "say what was queued", sessionv1.DispatchIntent_DISPATCH_INTENT_QUEUE)
	stop(queue)
	stopped(queue, "what was queued")

	instead := busy()
	send(t, eng1, instead.SessionId, "say what was sent instead", sessionv1.DispatchIntent_DISPATCH_INTENT_STEER)
	stopped(instead, "what was sent instead")
	_ = eng1.Close()

	check := func(eng *Engine, s stoppedTurn) {
		t.Helper()
		p := settled(t, eng, s.SessionId, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
		if r := run(p, s.ActiveRunId); r.Status != sessionv1.RunStatus_RUN_STATUS_INTERRUPTED || r.InterruptedBy.GetKind() != sessionv1.ActorKind_ACTOR_KIND_OWNER {
			t.Errorf("the stopped turn: %v by %v (%s)", r.Status, r.InterruptedBy, r.ErrorMessage)
		}
		for _, rq := range p.Requests {
			if rq.Status != sessionv1.RuntimeRequestStatus_RUNTIME_REQUEST_STATUS_DISMISSED {
				t.Errorf("what the stopped turn asked: %v", rq.Status)
			}
		}
		if n := restartNotices(p); n != 0 {
			t.Errorf("%d notices that the stopped turn goes on", n)
		}
		if last := p.Runs[len(p.Runs)-1]; s.next != "" && !slices.Equal(replies(p, last.RunId), []string{s.next}) {
			t.Errorf("behind it, the agent said %q, want %q", replies(p, last.RunId), s.next)
		}
	}
	for _, s := range turns {
		eng := open(s.left, scripted.NewDriver())
		eng.ResumeInterrupted()
		check(eng, s)
		_ = eng.Close()
	}
	drv := scripted.NewDriver()
	eng2 := open(dataDir, drv)
	defer eng2.Close()
	eng2.ResumeInterrupted()
	for _, s := range turns {
		check(eng2, s)
	}
	if n := drv.StartCount(); n != 2 {
		t.Errorf("%d agents started, want only those for the messages behind", n)
	}
}

// The owner stops hermeshd (StopAll first): what runs is stopped, and nothing goes on by itself once
// hermeshd is back. What the agents asked can still be answered then, and what was queued waits.
func TestStopAll(t *testing.T) {
	agentScripts(t)(map[string]string{"what is it": "say looking\nhang"})
	dataDir := t.TempDir()
	eng1, _, _ := openTestEngine(t, dataDir, time.Minute)
	begin := func(prompt string) *sessionv1.Session {
		return startTurn(t, eng1, &sessionv1.StartSessionRequest{InitialPrompt: prompt, RuntimeMode: identityv1.RuntimeMode_RUNTIME_MODE_SUPERVISED})
	}
	waits := func(prompt string) *sessionv1.Session {
		s := begin(prompt)
		settled(t, eng1, s.SessionId, sessionv1.SessionStatus_SESSION_STATUS_WAITING_INPUT)
		return s
	}
	busy, queue := begin("say on it\nhang"), begin("say on it\nhang")
	waitForReply(t, eng1, busy.SessionId, "on it")
	waitForReply(t, eng1, queue.SessionId, "on it")
	send(t, eng1, queue.SessionId, "say what was queued", sessionv1.DispatchIntent_DISPATCH_INTENT_QUEUE)
	idle := begin("say it is done")
	settled(t, eng1, idle.SessionId, sideIdle)
	aside := send(t, eng1, openSide(t, eng1, idle.SessionId), "what is it", sessionv1.DispatchIntent_DISPATCH_INTENT_AUTO).Session
	waitForReply(t, eng1, aside.SessionId, "looking")
	approval := waits("shell make deploy|deployed")
	question, plan := waits("ask Color|Which one?|red,blue\nsay thanks"), waits("propose-plan Refactor|1. Build it")

	if err := eng1.StopAll(context.Background(), sideOwner); err != nil {
		t.Fatal(err)
	}
	check := func(eng *Engine) {
		t.Helper()
		for _, s := range []*sessionv1.Session{busy, queue, aside, approval} {
			p, want := session(t, eng, s.SessionId), sideIdle
			if s == queue {
				want = sessionv1.SessionStatus_SESSION_STATUS_QUEUED
			}
			if r := run(p, s.ActiveRunId); p.Session.Status != want || p.Session.PendingRequestId != "" || restartNotices(p) != 0 ||
				r.Status != sessionv1.RunStatus_RUN_STATUS_INTERRUPTED || r.InterruptedBy.GetKind() != sessionv1.ActorKind_ACTOR_KIND_OWNER {
				t.Errorf("%q: %v, pending %q, its turn %v by %v", r.Prompt, p.Session.Status, p.Session.PendingRequestId, r.Status, r.InterruptedBy)
			}
		}
		if p := session(t, eng, queue.SessionId); !p.Session.QueueHeld || p.Session.QueuedRunCount != 1 {
			t.Errorf("queued: %d, held: %v", p.Session.QueuedRunCount, p.Session.QueueHeld)
		}
		for _, s := range []*sessionv1.Session{question, plan} {
			if p := session(t, eng, s.SessionId); p.Session.Status != sessionv1.SessionStatus_SESSION_STATUS_WAITING_INPUT || p.Requests[0].Status != sessionv1.RuntimeRequestStatus_RUNTIME_REQUEST_STATUS_PENDING {
				t.Errorf("%q: %v, what it asks: %v", p.Runs[0].Prompt, p.Session.Status, p.Requests[0].Status)
			}
		}
	}
	check(eng1)
	_ = eng1.Close()

	eng2, drv, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng2.Close()
	eng2.ResumeInterrupted()
	check(eng2)
	if n := drv.StartCount(); n != 0 {
		t.Fatalf("%d agents started by themselves", n)
	}

	// The owner goes on where they want to.
	if _, err := eng2.RespondRuntimeRequest(context.Background(), sideOwner, &sessionv1.RespondRuntimeRequestRequest{
		SessionId: question.SessionId, RequestId: session(t, eng2, question.SessionId).Session.PendingRequestId,
		Answers: map[string]*sessionv1.QuestionAnswer{"Color": {SelectedOptions: []string{"red"}}},
	}); err != nil {
		t.Fatal(err)
	}
	settled(t, eng2, question.SessionId, sideIdle)
	if _, err := eng2.ManageQueue(context.Background(), sideOwner, &sessionv1.ManageQueueRequest{SessionId: queue.SessionId, Operation: sessionv1.QueueOperation_QUEUE_OPERATION_RESUME_QUEUE}); err != nil {
		t.Fatal(err)
	}
	settled(t, eng2, queue.SessionId, sideIdle)
	if p := session(t, eng2, queue.SessionId); !slices.ContainsFunc(p.Items, func(it *sessionv1.TurnItem) bool { return it.Text == "what was queued" }) {
		t.Errorf("the queued message was not run: %v", p.Items)
	}
}

// A turn hermeshd ends in each time it goes on may be what ends it: after three times it is left
// to the owner, as a crash.
func TestRestartGivesUpOnATurnThatKeepsEnding(t *testing.T) {
	dataDir := t.TempDir()
	eng, _, _ := openTestEngine(t, dataDir, time.Minute)
	sess := startTurn(t, eng, &sessionv1.StartSessionRequest{InitialPrompt: "say on it\nhang"})
	sid, runID := sess.SessionId, sess.ActiveRunId
	waitForReply(t, eng, sid, "on it")
	send(t, eng, sid, "say queued", sessionv1.DispatchIntent_DISPATCH_INTENT_QUEUE)
	for i := 1; i <= 3; i++ {
		_ = eng.Close()
		var drv *scripted.Driver
		eng, drv, _ = openTestEngine(t, dataDir, time.Minute)
		eng.ResumeInterrupted()
		for deadline := time.Now().Add(8 * time.Second); len(replies(session(t, eng, sid), runID)) != i+1; time.Sleep(15 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("restart %d: the turn did not go on (%d agents started)", i, drv.StartCount())
			}
		}
	}
	_ = eng.Close()
	eng, drv, _ := openTestEngine(t, dataDir, time.Minute)
	defer eng.Close()
	eng.ResumeInterrupted()
	p := session(t, eng, sid)
	if p.Session.Status != sessionv1.SessionStatus_SESSION_STATUS_CRASHED || !p.Session.QueueHeld || run(p, runID).ErrorCode != "daemon_restarted" || drv.StartCount() != 0 {
		t.Fatalf("after three times: %v, held=%v, run %s, %d agents started", p.Session.Status, p.Session.QueueHeld, run(p, runID).ErrorCode, drv.StartCount())
	}
}

// A second agent in the same turn numbers its items from one again: what the first said stays.
func TestRetryKeepsWhatWasSaid(t *testing.T) {
	agentScripts(t)(map[string]string{"continue from where you stopped.": "say the second half"})
	eng, _, _ := openLivenessTestEngine(t, Config{
		Drivers: map[string]runtime.Driver{"scripted": scripted.NewDriver()}, IncludeScripted: true, RetryDelay: 20 * time.Millisecond,
	})
	defer eng.Close()
	sess := startTurn(t, eng, &sessionv1.StartSessionRequest{
		ProjectId: "repo", InitialPrompt: "say the first half\nfail-times 1 request failed: Post \"https://x/y\": EOF",
	})
	p := settled(t, eng, sess.SessionId, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	if got := replies(p, sess.ActiveRunId); !slices.Equal(got, []string{"the first half", "the second half"}) {
		t.Fatalf("the turn's replies: %q", got)
	}
}

package kernel

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel/store"
	"github.com/hermeshai/hermesh/internal/runtime"
	"github.com/hermeshai/hermesh/internal/runtime/scripted"
)

// pidSession 假装是 ACP 子进程：内核只认 AgentProcess，不关心驱动名字。
type pidSession struct {
	runtime.Session
	pid    int
	exited chan struct{}
}

func (s *pidSession) AgentPID() int {
	select {
	case <-s.exited:
		return 0
	default:
		return s.pid
	}
}

func (s *pidSession) AgentExited() <-chan struct{} { return s.exited }

type pidDriver struct {
	*scripted.Driver
	mu   sync.Mutex
	n    int
	last *pidSession
}

func (d *pidDriver) StartSession(ctx context.Context, spec runtime.StartSpec) (runtime.Session, error) {
	inner, err := d.Driver.StartSession(ctx, spec)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.n++
	s := &pidSession{Session: inner, pid: 1000 + d.n, exited: make(chan struct{})}
	d.last = s
	d.mu.Unlock()
	return s, nil
}

func (d *pidDriver) current() *pidSession {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.last
}

func TestAgentPIDPropagatesAndClearsOnExit(t *testing.T) {
	ctx := context.Background()
	drv := &pidDriver{Driver: scripted.NewDriver()}
	eng, owner, _ := openLivenessTestEngine(t, Config{
		Drivers:         map[string]runtime.Driver{"scripted": drv},
		IncludeScripted: true,
		StallTimeout:    -1,
	})
	defer eng.Close()

	host, err := os.Hostname()
	if err != nil || host == "" {
		t.Fatalf("hostname: %v", err)
	}

	launched, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{
		ProjectId:     "repo",
		RuntimeMode:   identityv1.RuntimeMode_RUNTIME_MODE_FULL_ACCESS,
		InitialPrompt: "hang",
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := launched.Session.SessionId

	waitAgentProc := func(want int32) *sessionv1.Session {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		var last *sessionv1.Session
		for time.Now().Before(deadline) {
			proj, gErr := eng.GetSession(ctx, owner, sid)
			if gErr == nil {
				last = proj.Session
				if last.GetAgentPid() == want {
					return last
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("agent pid = %d, want %d (host %q)", last.GetAgentPid(), want, last.GetAgentHost())
		return nil
	}

	got := waitAgentProc(1001)
	if got.GetAgentHost() != host {
		t.Fatalf("host = %q, want %q", got.GetAgentHost(), host)
	}
	listed, err := eng.ListSessions(ctx, owner, &sessionv1.ListSessionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var listedPID int32
	for _, s := range listed.Sessions {
		if s.SessionId == sid {
			listedPID = s.AgentPid
		}
	}
	if listedPID != 1001 {
		t.Fatalf("list pid = %d, want 1001", listedPID)
	}

	// 同步层：WatchSessions 要把带 pid 的会话推给客户端。
	watchCtx, watchCancel := context.WithCancel(ctx)
	defer watchCancel()
	seen := make(chan int32, 8)
	go func() {
		_ = eng.WatchSessions(watchCtx, owner, false, func(m *sessionv1.WatchSessionsResponse) error {
			for _, s := range m.Sessions {
				if s.SessionId == sid {
					select {
					case seen <- s.AgentPid:
					default:
					}
				}
			}
			return nil
		})
	}()
	deadline := time.Now().Add(3 * time.Second)
	var watched int32 = -1
	for time.Now().Before(deadline) && watched != 1001 {
		select {
		case watched = <-seen:
		case <-time.After(20 * time.Millisecond):
		}
	}
	if watched != 1001 {
		t.Fatalf("watch pid = %d, want 1001", watched)
	}

	cur := drv.current()
	close(cur.exited)
	_ = cur.Close()
	waitAgentProc(0)
	// pid 清掉只说明子进程没了。崩溃回合还没收尾时发消息会被排队，崩溃后队列会被按住，重拉起就不会发生。
	waitForSessionStatus(t, eng, owner, sid, sessionv1.SessionStatus_SESSION_STATUS_CRASHED)

	if _, err := eng.DispatchMessage(ctx, owner, &sessionv1.DispatchMessageRequest{
		SessionId: sid,
		Text:      "say after respawn",
	}); err != nil {
		t.Fatal(err)
	}
	again := waitAgentProc(1002)
	if again.GetAgentHost() != host {
		t.Fatalf("respawn host = %q, want %q", again.GetAgentHost(), host)
	}
	next := drv.current()
	close(next.exited)
	_ = next.Close()
	waitAgentProc(0)
}

func TestPlainDriverLeavesAgentPIDUnset(t *testing.T) {
	ctx := context.Background()
	eng, owner, _ := openLivenessTestEngine(t, Config{
		Drivers:         map[string]runtime.Driver{"scripted": scripted.NewDriver()},
		IncludeScripted: true,
	})
	defer eng.Close()
	res, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{
		ProjectId:     "repo",
		RuntimeMode:   identityv1.RuntimeMode_RUNTIME_MODE_FULL_ACCESS,
		InitialPrompt: "say hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	settled := waitForSessionStatus(t, eng, owner, res.Session.SessionId, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
	if settled.Session.GetAgentPid() != 0 || settled.Session.GetAgentHost() != "" {
		t.Fatalf("non-ACP session pid=%d host=%q", settled.Session.GetAgentPid(), settled.Session.GetAgentHost())
	}
}

func TestStartupClearsAgentPIDFromPreviousProcess(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	eng, _, _ := openLivenessTestEngine(t, Config{
		DataDir:         dir,
		Drivers:         map[string]runtime.Driver{"scripted": scripted.NewDriver()},
		IncludeScripted: true,
	})
	_, err := eng.Store().Mutate(func(tx *store.Tx) error {
		return tx.PutSession(&sessionv1.Session{
			SessionId: "s_stale_pid",
			ProjectId: "repo",
			MachineId: "m_liveness",
			Status:    sessionv1.SessionStatus_SESSION_STATUS_IDLE,
			AgentPid:  4242,
			AgentHost: "old-host",
			CreatedAt: timestamppb.Now(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Close(); err != nil {
		t.Fatal(err)
	}

	eng, owner, _ := openLivenessTestEngine(t, Config{
		DataDir:         dir,
		Drivers:         map[string]runtime.Driver{"scripted": scripted.NewDriver()},
		IncludeScripted: true,
	})
	defer eng.Close()
	proj, err := eng.GetSession(ctx, owner, "s_stale_pid")
	if err != nil {
		t.Fatal(err)
	}
	if proj.Session.GetAgentPid() != 0 || proj.Session.GetAgentHost() != "" {
		t.Fatalf("stale pid survived restart: pid=%d host=%q", proj.Session.GetAgentPid(), proj.Session.GetAgentHost())
	}
}

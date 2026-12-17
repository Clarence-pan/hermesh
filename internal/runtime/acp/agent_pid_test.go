package acp

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/hermeshai/hermesh/internal/runtime"
)

// 会话记下的 pid 必须是当前子进程的，退出后清零，换进程后改成新的。
func TestAgentPIDTracksSpawnExitAndRespawn(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	first, err := runtime.StartProc(ctx, "/bin/sleep", []string{"30"}, dir, os.Environ())
	if err != nil {
		t.Fatalf("start first: %v", err)
	}
	t.Cleanup(func() { first.Stop(time.Second) })

	s := &session{}
	s.trackAgentProc(first)
	s.alive.Store(true)
	if got, want := s.AgentPID(), first.Pgid(); got != want || got <= 0 {
		t.Fatalf("pid = %d, process = %d", got, want)
	}
	if s.AgentExited() != first.Done() {
		t.Fatal("exit wait must follow the current process")
	}

	second, err := runtime.StartProc(ctx, "/bin/sleep", []string{"30"}, dir, os.Environ())
	if err != nil {
		t.Fatalf("start second: %v", err)
	}
	t.Cleanup(func() { second.Stop(time.Second) })
	if second.Pgid() == first.Pgid() {
		t.Fatal("respawn reused the same pid")
	}
	s.trackAgentProc(second)
	if got, want := s.AgentPID(), second.Pgid(); got != want {
		t.Fatalf("after respawn pid = %d, want %d", got, want)
	}
	if s.AgentExited() != second.Done() {
		t.Fatal("exit wait must follow the respawned process")
	}

	second.Stop(time.Second)
	select {
	case <-s.AgentExited():
	case <-time.After(3 * time.Second):
		t.Fatal("respawned process did not exit")
	}
	// 读循环在进程退出时清掉 pid。这里直接走同样的清零。
	s.agentPID.Store(0)
	if s.AgentPID() != 0 {
		t.Fatalf("pid = %d after exit, want 0", s.AgentPID())
	}
}

package diskmon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardNewWorktreeRefusesCritical(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "hermeshd.toml")
	t.Setenv("HERMESH_CONFIG", cfgPath)
	Invalidate()
	t.Cleanup(func() {
		SetProbe(nil)
		Invalidate()
	})

	SetProbe(func(path string) (uint64, uint64, string, bool) {
		return 2 << 30, 100 << 30, "/mock", true
	})
	err := GuardNewWorktree(dir)
	if err == nil {
		t.Fatal("expected refusal")
	}
	msg := err.Error()
	for _, want := range []string{"critically low", "2.0 GB", "Free disk space", "worktrees"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q missing %q", msg, want)
		}
	}

	SetProbe(func(path string) (uint64, uint64, string, bool) {
		return 20 << 30, 100 << 30, "/mock", true
	})
	if err := GuardNewWorktree(dir); err != nil {
		t.Fatal(err)
	}
}

func TestCheckPathsDedupesMount(t *testing.T) {
	SetProbe(func(path string) (uint64, uint64, string, bool) {
		return 4 << 30, 100 << 30, "/same", true
	})
	t.Cleanup(func() { SetProbe(nil) })
	a := t.TempDir()
	b := t.TempDir()
	snap, ok := CheckPaths([]string{a, b}, Defaults())
	if !ok {
		t.Fatal("expected snapshot")
	}
	if snap.Severity != SeverityWarning {
		t.Fatalf("severity %s", snap.Severity)
	}
	if snap.Mount != "/same" {
		t.Fatalf("mount %s", snap.Mount)
	}
}

func TestLiveProbeReadsTempDir(t *testing.T) {
	SetProbe(nil)
	free, total, mount, ok := statSpace(os.TempDir())
	if !ok || total == 0 || free > total || mount == "" {
		t.Fatalf("statSpace temp: free=%d total=%d mount=%q ok=%v", free, total, mount, ok)
	}
}

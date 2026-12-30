package vcs

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hermeshai/hermesh/internal/diskmon"
)

func TestPrepareWorktreeRefusesWhenDiskCritical(t *testing.T) {
	diskmon.SetProbe(func(path string) (uint64, uint64, string, bool) {
		return 2 << 30, 80 << 30, "/mock-disk", true
	})
	t.Cleanup(func() { diskmon.SetProbe(nil) })

	repo := initTestRepo(t)
	mgr := NewManager(filepath.Join(t.TempDir(), "worktrees"))
	_, _, _, err := mgr.PrepareWorktree(context.Background(), repo, "s_low", "main", "")
	if err == nil {
		t.Fatal("expected worktree creation to be refused")
	}
	if !strings.Contains(err.Error(), "critically low") {
		t.Fatalf("error: %v", err)
	}

	diskmon.SetProbe(func(path string) (uint64, uint64, string, bool) {
		return 40 << 30, 80 << 30, "/mock-disk", true
	})
	if _, _, _, err := mgr.PrepareWorktree(context.Background(), repo, "s_ok", "main", ""); err != nil {
		t.Fatal(err)
	}
}

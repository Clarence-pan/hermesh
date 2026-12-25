package kernel

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel/store"
	"github.com/hermeshai/hermesh/internal/workspace"
)

func TestScratchSessionsGetUniqueDirs(t *testing.T) {
	eng, _, _ := openTestEngine(t, t.TempDir(), time.Minute)
	defer eng.Close()
	owner := OwnerPrincipal("dev_owner", "Owner")
	ctx := context.Background()

	a, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "one", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	b, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "two", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	pathA := a.Session.GetWorkspaceStrategy().GetWorktreePath()
	pathB := b.Session.GetWorkspaceStrategy().GetWorktreePath()
	if pathA == "" || pathB == "" || pathA == pathB {
		t.Fatalf("unique dirs: %q %q", pathA, pathB)
	}
	prefix, err := workspace.CurrentExpandedPrefix()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(pathA) != prefix || filepath.Dir(pathB) != prefix {
		t.Fatalf("dirs not under prefix %s: %s %s", prefix, pathA, pathB)
	}
	for _, p := range []string{pathA, pathB} {
		name := filepath.Base(p)
		if len(name) > 12 {
			t.Fatalf("scratch dir name %q length %d > 12", name, len(name))
		}
	}
	if _, err := os.Stat(pathA); err != nil {
		t.Fatal(err)
	}
	if a.Session.GetProjectId() != ScratchProjectID || b.Session.GetProjectId() != ScratchProjectID {
		t.Fatalf("project ids %q %q", a.Session.GetProjectId(), b.Session.GetProjectId())
	}
	wd, err := eng.resolveWorkdir(a.Session)
	if err != nil || wd != pathA {
		t.Fatalf("resolveWorkdir = %q %v, want %q", wd, err, pathA)
	}

	listed, err := eng.ListSessions(ctx, owner, &sessionv1.ListSessionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, s := range listed.Sessions {
		if s.SessionId == a.Session.SessionId || s.SessionId == b.Session.SessionId {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("session list missing scratch sessions, found %d", found)
	}
}

func TestLegacyScratchSessionKeepsSharedDir(t *testing.T) {
	eng, _, _ := openTestEngine(t, t.TempDir(), time.Minute)
	defer eng.Close()
	owner := OwnerPrincipal("dev_owner", "Owner")
	ctx := context.Background()

	started, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "legacy", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := eng.st.Session(started.Session.SessionId)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟升级前的旧会话：没有独立路径，继续用共享 scratch 目录。
	sess.WorkspaceStrategy.WorktreePath = ""
	if _, err := eng.st.Mutate(func(tx *store.Tx) error {
		return tx.PutSession(sess)
	}); err != nil {
		t.Fatal(err)
	}
	wd, err := eng.resolveWorkdir(sess)
	if err != nil {
		t.Fatal(err)
	}
	if wd != eng.scratchDir {
		t.Fatalf("legacy workdir = %q, want shared %q", wd, eng.scratchDir)
	}
}

func TestScratchWorkspaceSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "hermeshd.toml")
	t.Setenv("HERMESH_CONFIG", cfgPath)
	workspace.Invalidate()
	if err := os.WriteFile(cfgPath, []byte("[auto_approval]\nmode = \"off\"\n\n[sandbox]\nenabled = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	eng, _, _ := openTestEngine(t, t.TempDir(), time.Minute)
	defer eng.Close()

	got, err := eng.GetScratchWorkspaceSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.GetPrefix() != workspace.DefaultPrefix {
		t.Fatalf("default prefix %q", got.GetPrefix())
	}
	if !got.GetUniqueDirs() {
		t.Fatal("unique dirs should default on")
	}

	custom := filepath.Join(dir, "custom-scratch")
	saved, err := eng.SetScratchWorkspaceSettings(&sessionv1.ScratchWorkspaceSettings{Prefix: custom, UniqueDirs: true})
	if err != nil {
		t.Fatal(err)
	}
	if saved.GetExpandedPath() != custom {
		t.Fatalf("expanded %q", saved.GetExpandedPath())
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "[auto_approval]") || !strings.Contains(text, "[sandbox]") || !strings.Contains(text, "custom-scratch") {
		t.Fatalf("settings save dropped other sections:\n%s", raw)
	}

	started, err := eng.StartSession(context.Background(), OwnerPrincipal("dev_owner", "Owner"), &sessionv1.StartSessionRequest{Title: "custom", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(started.Session.GetWorkspaceStrategy().GetWorktreePath()) != custom {
		t.Fatalf("session dir %q not under custom prefix", started.Session.GetWorkspaceStrategy().GetWorktreePath())
	}

	restored, err := eng.SetScratchWorkspaceSettings(&sessionv1.ScratchWorkspaceSettings{Prefix: "", UniqueDirs: true})
	if err != nil {
		t.Fatal(err)
	}
	if restored.GetPrefix() != workspace.DefaultPrefix {
		t.Fatalf("empty save prefix %q", restored.GetPrefix())
	}
	if !restored.GetUniqueDirs() {
		t.Fatal("unique dirs should remain on after restoring the default prefix")
	}
}

func TestScratchUniqueDirsSwitchOffUsesSharedDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "hermeshd.toml")
	prefix := filepath.Join(dir, "workspace")
	// 先把前缀隔到临时目录，避免开关仍开着时写进真实家目录。
	if err := os.WriteFile(cfgPath, []byte("[workspace]\nscratch_prefix = \""+prefix+"\"\nunique_dirs = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMESH_CONFIG", cfgPath)
	workspace.Invalidate()

	eng, _, _ := openTestEngine(t, t.TempDir(), time.Minute)
	defer eng.Close()
	owner := OwnerPrincipal("dev_owner", "Owner")
	ctx := context.Background()

	on, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "on", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	unique := on.Session.GetWorkspaceStrategy().GetWorktreePath()
	if unique == "" {
		t.Fatal("expected a unique dir while the switch is on")
	}

	if _, err := eng.SetScratchWorkspaceSettings(&sessionv1.ScratchWorkspaceSettings{Prefix: prefix, UniqueDirs: false}); err != nil {
		t.Fatal(err)
	}
	offA, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "off-a", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	offB, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "off-b", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	if offA.Session.GetWorkspaceStrategy().GetWorktreePath() != "" || offB.Session.GetWorkspaceStrategy().GetWorktreePath() != "" {
		t.Fatalf("switch off should leave worktree path empty: %q %q", offA.Session.GetWorkspaceStrategy().GetWorktreePath(), offB.Session.GetWorkspaceStrategy().GetWorktreePath())
	}
	wdA, err := eng.resolveWorkdir(offA.Session)
	if err != nil {
		t.Fatal(err)
	}
	wdB, err := eng.resolveWorkdir(offB.Session)
	if err != nil {
		t.Fatal(err)
	}
	if wdA != eng.scratchDir || wdB != eng.scratchDir {
		t.Fatalf("shared dir: %q %q want %q", wdA, wdB, eng.scratchDir)
	}
	// 开关关掉后，先前已经分配独立目录的会话仍走自己的路径。
	wdOn, err := eng.resolveWorkdir(on.Session)
	if err != nil || wdOn != unique {
		t.Fatalf("existing unique session = %q %v, want %q", wdOn, err, unique)
	}

	if _, err := eng.SetScratchWorkspaceSettings(&sessionv1.ScratchWorkspaceSettings{Prefix: prefix, UniqueDirs: true}); err != nil {
		t.Fatal(err)
	}
	again, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{Title: "on-again", ProjectId: ScratchProjectID})
	if err != nil {
		t.Fatal(err)
	}
	if again.Session.GetWorkspaceStrategy().GetWorktreePath() == "" {
		t.Fatal("turning the switch back on should allocate a unique dir")
	}
}

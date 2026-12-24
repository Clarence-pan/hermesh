package skills

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSkill(t *testing.T, dir, name, desc string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: " + desc + "\n---\n# " + name + "\n"
	if err := os.WriteFile(filepath.Join(dir, name, skillFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, q Query) []string {
	t.Helper()
	var out []string
	for _, s := range List(q) {
		out = append(out, s.Name+"@"+s.Source)
	}
	return out
}

func TestDiscoverFiltersByAgentAndMergesSources(t *testing.T) {
	Invalidate()
	home := t.TempDir()
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, filepath.Join(work, ".claude", "skills"), "review", "Project review")
	writeSkill(t, filepath.Join(home, ".claude", "skills"), "notes", "User notes")
	writeSkill(t, filepath.Join(work, ".agents", "skills"), "lint", "Project lint")
	writeSkill(t, filepath.Join(home, ".codex", "skills"), "legacy", "Old Codex")
	writeSkill(t, filepath.Join(home, ".her", "skills"), "weekly", "Her weekly")
	writeSkill(t, filepath.Join(home, ".omp", "agent", "skills"), "ship", "OMP ship")

	claude := names(t, Query{Agent: "claude", Workdir: work, Home: home, Refresh: true})
	if !contains(claude, "review@project") || !contains(claude, "notes@user") {
		t.Fatalf("claude skills = %v", claude)
	}
	if contains(claude, "lint@project") || contains(claude, "weekly@user") {
		t.Fatalf("claude should not see other agents' folders: %v", claude)
	}

	codex := names(t, Query{Agent: "codex", Workdir: work, Home: home, Refresh: true})
	if !contains(codex, "lint@project") || !contains(codex, "legacy@user") {
		t.Fatalf("codex skills = %v", codex)
	}
	if contains(codex, "review@project") {
		t.Fatalf("codex should not read .claude/skills: %v", codex)
	}

	her := names(t, Query{Agent: "her", Workdir: work, Home: home, Refresh: true})
	if !contains(her, "weekly@user") || !contains(her, "lint@project") {
		t.Fatalf("her skills = %v", her)
	}

	omp := names(t, Query{Agent: "omp", Workdir: work, Home: home, Refresh: true})
	if !contains(omp, "ship@user") || !contains(omp, "lint@project") {
		t.Fatalf("omp skills = %v", omp)
	}
}

func TestProjectSkillShadowsUserSkillOfTheSameName(t *testing.T) {
	Invalidate()
	home := t.TempDir()
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, filepath.Join(work, ".claude", "skills"), "review", "Project")
	writeSkill(t, filepath.Join(home, ".claude", "skills"), "review", "User")
	got := List(Query{Agent: "claude", Workdir: work, Home: home, Refresh: true})
	if len(got) != 1 || got[0].Source != "project" || got[0].Description != "Project" {
		t.Fatalf("shadow = %+v", got)
	}
}

func TestCacheAvoidsRescanUntilRefreshOrTTL(t *testing.T) {
	Invalidate()
	home := t.TempDir()
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, filepath.Join(work, ".claude", "skills"), "one", "First")
	q := Query{Agent: "claude", Workdir: work, Home: home}
	if got := List(q); len(got) != 1 {
		t.Fatalf("first list = %v", got)
	}
	writeSkill(t, filepath.Join(work, ".claude", "skills"), "two", "Second")
	if got := List(q); len(got) != 1 {
		t.Fatalf("cached list should stay stale, got %v", got)
	}
	q.Refresh = true
	if got := List(q); len(got) != 2 {
		t.Fatalf("refresh should rescan, got %v", got)
	}

	Invalidate()
	writeSkill(t, filepath.Join(work, ".claude", "skills"), "three", "Third")
	q.Refresh = false
	_ = List(q)
	cacheMu.Lock()
	key := q.Agent + "\x00" + q.Workdir + "\x00" + q.Home
	hit := cache[key]
	hit.at = time.Now().Add(-cacheTTL - time.Second)
	cache[key] = hit
	cacheMu.Unlock()
	if got := List(q); len(got) < 3 {
		t.Fatalf("expired cache should rescan, got %v", got)
	}
}

func TestMentionFormats(t *testing.T) {
	if Mention("her", "weekly") != "/skill:weekly" {
		t.Fatal(Mention("her", "weekly"))
	}
	if Mention("codex", "lint") != "$lint" {
		t.Fatal(Mention("codex", "lint"))
	}
	if Mention("claude", "review") != "/review" {
		t.Fatal(Mention("claude", "review"))
	}
	if Mention("pi", "x") != "/skill:x" {
		t.Fatal(Mention("pi", "x"))
	}
	if Mention("omp", "ship") != "/skill:ship" {
		t.Fatal(Mention("omp", "ship"))
	}
}

func TestAgentKey(t *testing.T) {
	if AgentKey("her", "", "her") != "her" {
		t.Fatal("her")
	}
	if AgentKey("acp", "omp", "omp") != "omp" {
		t.Fatal("omp")
	}
	if AgentKey("claude", "", "claude") != "claude" {
		t.Fatal("claude")
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

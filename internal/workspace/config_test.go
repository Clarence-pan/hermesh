package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDefaultPrefixIsHomeHerWorkspace(t *testing.T) {
	home := t.TempDir()
	got, err := ExpandPrefix("", home)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".her", "workspace")
	if got != want {
		t.Fatalf("default prefix = %q, want %q", got, want)
	}
	got, err = ExpandPrefix(DefaultPrefix, home)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("~/ expansion = %q, want %q", got, want)
	}
}

func TestExpandHomeAndDollarHome(t *testing.T) {
	home := t.TempDir()
	cases := []struct {
		in, want string
	}{
		{"~", home},
		{"$HOME", home},
		{"${HOME}", home},
		{"~/.her/workspace", filepath.Join(home, ".her", "workspace")},
		{"$HOME/.her/workspace", filepath.Join(home, ".her", "workspace")},
		{"${HOME}/.her/workspace", filepath.Join(home, ".her", "workspace")},
		{filepath.Join(home, "custom"), filepath.Join(home, "custom")},
	}
	for _, c := range cases {
		got, err := ExpandPrefix(c.in, home)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("%s: got %q want %q", c.in, got, c.want)
		}
	}
	if _, err := ExpandPrefix("relative/path", home); err == nil {
		t.Fatal("relative path should be rejected")
	}
	if _, err := ExpandPrefix("~other/x", home); err == nil {
		t.Fatal("~other should be rejected")
	}
}

func TestNormalizePrefixEmptyRestoresDefault(t *testing.T) {
	got, err := NormalizePrefix("  ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("empty prefix should stay empty for restore, got %q", got)
	}
	got, err = NormalizePrefix("  ~/.her/workspace/  ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "~/.her/workspace" {
		t.Fatalf("cleaned = %q", got)
	}
}

func TestScratchDirNameLengthAndCharset(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		name, err := scratchDirName()
		if err != nil {
			t.Fatal(err)
		}
		if len(name) > scratchNameMax {
			t.Fatalf("name %q length %d > %d", name, len(name), scratchNameMax)
		}
		if !validScratchDirName(name) {
			t.Fatalf("invalid filesystem name %q", name)
		}
		if !strings.HasPrefix(name, scratchNamePrefix) {
			t.Fatalf("name %q missing prefix %q", name, scratchNamePrefix)
		}
		if seen[name] {
			t.Fatalf("duplicate generated name %q", name)
		}
		seen[name] = true
	}
}

func TestAllocDirUniqueAndCreatesParents(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "nested", "workspace")
	a, err := AllocDir(prefix)
	if err != nil {
		t.Fatal(err)
	}
	b, err := AllocDir(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("two sessions shared %s", a)
	}
	if filepath.Dir(a) != prefix || filepath.Dir(b) != prefix {
		t.Fatalf("dirs not under prefix: %s %s", a, b)
	}
	for _, dir := range []string{a, b} {
		name := filepath.Base(dir)
		if len(name) > scratchNameMax {
			t.Fatalf("allocated name %q length %d > %d", name, len(name), scratchNameMax)
		}
		if !validScratchDirName(name) {
			t.Fatalf("allocated invalid name %q", name)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAllocDirAvoidsExistingEntries(t *testing.T) {
	prefix := t.TempDir()
	takenDir := filepath.Join(prefix, "tmp-aaaaaaaa")
	if err := os.Mkdir(takenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	takenFile := filepath.Join(prefix, "tmp-bbbbbbbb")
	if err := os.WriteFile(takenFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	names := []string{"tmp-aaaaaaaa", "tmp-bbbbbbbb", "tmp-cccccccc"}
	i := 0
	orig := newScratchName
	newScratchName = func() (string, error) {
		if i >= len(names) {
			t.Fatalf("name generator exhausted after %d calls", i)
		}
		name := names[i]
		i++
		return name, nil
	}
	t.Cleanup(func() { newScratchName = orig })

	got, err := AllocDir(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "tmp-cccccccc" {
		t.Fatalf("got %q, want tmp-cccccccc after skipping existing dir and file", got)
	}
	if _, err := os.Stat(takenDir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(takenFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "keep" {
		t.Fatalf("existing file was overwritten: %q", raw)
	}
	if i != 3 {
		t.Fatalf("generator calls = %d, want 3", i)
	}
}

func TestAllocDirConcurrent(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "workspace")
	const n = 32
	got := make([]string, n)
	errc := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			dir, err := AllocDir(prefix)
			if err != nil {
				errc <- err
				return
			}
			got[i] = dir
		}(i)
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, dir := range got {
		if dir == "" {
			t.Fatal("empty dir")
		}
		name := filepath.Base(dir)
		if len(name) > scratchNameMax || !validScratchDirName(name) {
			t.Fatalf("concurrent name %q", name)
		}
		if seen[dir] {
			t.Fatalf("duplicate dir %s", dir)
		}
		seen[dir] = true
	}
}

func TestSaveKeepsAutoApprovalAndSandbox(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hermeshd.toml")
	initial := `
[auto_approval]
mode = "shadow"

[sandbox]
enabled = true
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Config{ScratchPrefix: "$HOME/tmp/scratch-root", UniqueDirs: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "[auto_approval]") || !strings.Contains(text, "[sandbox]") || !strings.Contains(text, "scratch-root") {
		t.Fatalf("saved file lost a section:\n%s", raw)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ScratchPrefix != "$HOME/tmp/scratch-root" {
		t.Fatalf("loaded prefix %q", got.ScratchPrefix)
	}

	if err := Save(path, Config{ScratchPrefix: "", UniqueDirs: true}); err != nil {
		t.Fatal(err)
	}
	got, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ScratchPrefix != DefaultPrefix {
		t.Fatalf("empty save should restore default, got %q", got.ScratchPrefix)
	}
	if !got.UniqueDirs {
		t.Fatal("unique dirs should stay on by default")
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[auto_approval]") || !strings.Contains(string(raw), "[sandbox]") {
		t.Fatalf("restoring default dropped other sections:\n%s", raw)
	}
}

func TestLoadMissingIsDefault(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ScratchPrefix != DefaultPrefix {
		t.Fatalf("%+v", cfg)
	}
	if !cfg.UniqueDirs {
		t.Fatal("missing config should enable unique dirs")
	}
}

func TestCurrentExpandedPrefixDoesNotUseHomeInTests(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "hermeshd.toml")
	if err := os.WriteFile(cfgPath, []byte("[workspace]\nscratch_prefix = \"~/.her/workspace\"\nunique_dirs = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMESH_CONFIG", cfgPath)
	Invalidate()
	t.Cleanup(Invalidate)
	got, err := CurrentExpandedPrefix()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	leaked := filepath.Join(home, ".her", "workspace")
	if got == leaked || strings.HasPrefix(got, leaked+string(os.PathSeparator)) {
		t.Fatalf("test prefix leaked into home: %s", got)
	}
}

func TestSaveUniqueDirsOffKeepsPrefixAndOtherSections(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hermeshd.toml")
	initial := `
[auto_approval]
mode = "shadow"

[sandbox]
enabled = true
`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Config{ScratchPrefix: "~/.her/workspace", UniqueDirs: false}); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.UniqueDirs {
		t.Fatal("unique dirs should be off")
	}
	if got.ScratchPrefix != "~/.her/workspace" {
		t.Fatalf("prefix %q", got.ScratchPrefix)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "[auto_approval]") || !strings.Contains(text, "[sandbox]") || !strings.Contains(text, "unique_dirs") {
		t.Fatalf("saved file:\n%s", raw)
	}
}

package herhost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareIsolatedHomeOmitsSessions(t *testing.T) {
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "config.toml"), []byte("model = \"mock/mock-1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(real, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(real, "sessions", "raw.jsonl")
	if err := os.WriteFile(secret, []byte("{\"secret\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	isolated, err := PrepareIsolatedHome(real)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(isolated) })

	if _, err := os.Stat(filepath.Join(isolated, "sessions", "raw.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("isolated home copied sessions: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(isolated, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "mock/mock-1") {
		t.Fatalf("config not copied: %s", got)
	}
}

func TestReflectArgsLockDownExec(t *testing.T) {
	args := strings.Join(ReflectArgs("/tmp/corpus", "review"), " ")
	for _, want := range []string{"mcp.enabled=false", "browser.enabled=false", "--no-save", "--tools read", "--permission-mode manual"} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing %q in %s", want, args)
		}
	}
	if strings.Contains(args, "--resume") {
		t.Fatalf("reflection exec must not resume a saved session: %s", args)
	}
}

func TestReflectEnvUsesIsolatedHomeAndJail(t *testing.T) {
	t.Setenv("HER_HOME", "/real/.her")
	env := strings.Join(ReflectEnv("/tmp/isolated", "/tmp/corpus"), "\n")
	if strings.Contains(env, "HER_HOME=/real/.her") {
		t.Fatalf("real HER_HOME leaked: %s", env)
	}
	if !strings.Contains(env, "HER_HOME=/tmp/isolated") {
		t.Fatalf("isolated HER_HOME missing: %s", env)
	}
	if !strings.Contains(env, "HER_READ_ROOT=/tmp/corpus") {
		t.Fatalf("read jail missing: %s", env)
	}
}

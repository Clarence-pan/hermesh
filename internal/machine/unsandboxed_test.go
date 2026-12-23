package machine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hermeshai/hermesh/internal/sandbox"
)

func TestAuthUnsandboxedRejectsMissingOrWrongToken(t *testing.T) {
	n := &Machine{}
	n.unsandboxed.tokens = map[string]string{"sess-token": "sess-1"}
	n.unsandboxed.herTok = "her-token"

	if _, err := n.authUnsandboxed("", "sess-1", ""); err == nil {
		t.Fatal("missing token should fail")
	}
	if _, err := n.authUnsandboxed("wrong", "sess-1", ""); err == nil {
		t.Fatal("wrong token should fail")
	}
	sid, err := n.authUnsandboxed("sess-token", "sess-1", "")
	if err != nil || sid != "sess-1" {
		t.Fatalf("good token: %s %v", sid, err)
	}
	if _, err := n.authUnsandboxed("sess-token", "other", ""); err == nil {
		t.Fatal("token bound to another session should fail")
	}
}

func TestBridgeOpenRequiresSandboxAndToggle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hermeshd.toml")
	t.Setenv("HERMESH_CONFIG", path)
	sandbox.Invalidate()

	if sandbox.BridgeOpen() {
		t.Fatal("default must be closed")
	}
	if err := os.WriteFile(path, []byte("[sandbox]\nenabled = true\nallow_unsandboxed_exec = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sandbox.Invalidate()
	if sandbox.BridgeOpen() {
		t.Fatal("toggle off must stay closed")
	}
	if err := os.WriteFile(path, []byte("[sandbox]\nenabled = false\nallow_unsandboxed_exec = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sandbox.Invalidate()
	if sandbox.BridgeOpen() {
		t.Fatal("sandbox off must stay closed")
	}
	if err := os.WriteFile(path, []byte("[sandbox]\nenabled = true\nallow_unsandboxed_exec = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sandbox.Invalidate()
	if !sandbox.BridgeOpen() {
		t.Fatal("both on should open the bridge")
	}
}

func TestUnsandboxedMCPInjectedOnlyWhenBridgeOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hermeshd.toml")
	t.Setenv("HERMESH_CONFIG", path)
	sandbox.Invalidate()
	n := &Machine{}
	n.unsandboxed.path = filepath.Join(dir, "unsandboxed.sock")
	if got := n.unsandboxedMCP("sess-1"); len(got) != 0 {
		t.Fatalf("disabled inject: %+v", got)
	}
}

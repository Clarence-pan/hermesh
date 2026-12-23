package e2e

import (
	"fmt"
	"os"
	"testing"

	"github.com/hermeshai/hermesh/internal/runtime/codex/codextest"
	"github.com/hermeshai/hermesh/internal/workspace"
)

// Real Codex runs (HERMESH_REAL_CLI, HERMESH_CHAOS) must not write threads
// or trusted projects into the user's own Codex state.
func TestMain(m *testing.M) {
	cleanup, err := codextest.IsolateHome()
	if err != nil {
		fmt.Fprintln(os.Stderr, "isolating CODEX_HOME:", err)
		os.Exit(1)
	}
	// These tests' agents stand for agents on other computers, though they
	// run on this one beside the machines: they reach them through the
	// relay. TestLocalAgent turns the local way on for its own.
	os.Setenv("HERMESH_LOCAL", "off")
	scratchDir, err := os.MkdirTemp("", "hermesh-e2e-workspace")
	if err != nil {
		fmt.Fprintln(os.Stderr, "isolating scratch workspace:", err)
		os.Exit(1)
	}
	if err := workspace.IsolateForTest(scratchDir); err != nil {
		fmt.Fprintln(os.Stderr, "isolating scratch workspace:", err)
		os.Exit(1)
	}
	code := m.Run()
	cleanup()
	_ = os.RemoveAll(scratchDir)
	os.Exit(code)
}

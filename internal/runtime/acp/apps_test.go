package acp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The DeepSeek Harness app puts its own dsh.cmd on the PATH ("Manage dsh
// Command"), a batch file Hermesh does not run: the app it belongs to is run
// instead, wherever it is installed.
func TestDeepSeekAppCommandOnPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Custom Folder", "DSH")
	write := func(p string) string {
		p = filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exe := write("DeepSeek Harness.exe")
	write("resources/app.asar")
	launcher := write("resources/runtime/cli/bin/dsh.cmd")

	a, _ := AgentByName("deepseek")
	a.Command = "dsh.cmd" // only Windows finds it as "dsh"
	p := &Provider{Agent: a, PathEnv: filepath.Dir(launcher)}
	bin, pre, env := p.command()
	script := filepath.Join(root, filepath.FromSlash("resources/app.asar/dsh/node_modules/@deepseek-ai/dsh-desktop-host/lib/cli.js"))
	if bin != exe || !slices.Equal(pre, []string{"--expose-internals", script}) || !slices.Equal(env, []string{"ELECTRON_RUN_AS_NODE=1"}) {
		t.Fatalf("the app's launcher: %q %q %q", bin, pre, env)
	}

	// npm's dsh.cmd is not the app's: it is run as it is.
	npm := write("npm/dsh.cmd")
	p.PathEnv = filepath.Dir(npm)
	if bin, pre, env := p.command(); bin != npm || pre != nil || env != nil {
		t.Fatalf("npm's shim: %q %q %q", bin, pre, env)
	}
}

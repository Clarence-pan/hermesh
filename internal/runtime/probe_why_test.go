package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func writeShebangScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// 沙箱准备失败即使包着 ENOENT，也不能当成缺解释器。
func TestWhyFailedSandboxErrorIsNotMissingRuntime(t *testing.T) {
	bin := writeShebangScript(t, "#!/usr/bin/env node\n")
	cases := []error{
		&sandboxError{err: os.ErrNotExist},
		&sandboxError{err: syscall.ENOENT},
		&sandboxError{err: &os.LinkError{
			Op:  "rename",
			Old: "/tmp/agents.sb.tmp",
			New: "/tmp/agents.sb",
			Err: syscall.ENOENT,
		}},
	}
	for _, err := range cases {
		p, d := whyFailed(context.Background(), bin, err, "")
		if p != ProblemFailed {
			t.Fatalf("sandbox error %v: got %v %q, want ProblemFailed", err, p, d)
		}
		if d != err.Error() {
			t.Fatalf("sandbox error detail %q, want original %q", d, err.Error())
		}
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOENT) {
			t.Fatalf("fixture should wrap ENOENT: %v", err)
		}
	}
}

// rename 的 LinkError ENOENT 即使没包 sandboxError，也不能当成缺解释器。
func TestWhyFailedRenameENOENTIsNotMissingRuntime(t *testing.T) {
	bin := writeShebangScript(t, "#!/usr/bin/env node\n")
	err := &os.LinkError{
		Op:  "rename",
		Old: "/data/sandbox/agents.sb.tmp",
		New: "/data/sandbox/agents.sb",
		Err: syscall.ENOENT,
	}
	p, d := whyFailed(context.Background(), bin, err, "")
	if p != ProblemFailed {
		t.Fatalf("got %v %q, want ProblemFailed", p, d)
	}
	if d != err.Error() {
		t.Fatalf("detail %q, want %q", d, err.Error())
	}
}

// 真正的 exec 缺解释器仍应报 ProblemMissingRuntime。
func TestWhyFailedKeepsMissingRuntimeForExecENOENT(t *testing.T) {
	bin := writeShebangScript(t, "#!/hermesh/no/such/node\n")
	err := &os.PathError{Op: "fork/exec", Path: bin, Err: syscall.ENOENT}
	p, d := whyFailed(context.Background(), bin, err, "")
	if p != ProblemMissingRuntime || d != "node" {
		t.Fatalf("got %v %q, want missing runtime node", p, d)
	}

	envBin := writeShebangScript(t, "#!/usr/bin/env hermesh-no-such-runtime\n")
	p, d = whyFailed(context.Background(), envBin, errors.New("exit status 127"), "env: hermesh-no-such-runtime: No such file or directory")
	if p != ProblemMissingRuntime || d != "hermesh-no-such-runtime" {
		t.Fatalf("env missing: got %v %q", p, d)
	}

	p, d = whyFailed(context.Background(), bin, errors.New("exit status 126"), "bad interpreter: /hermesh/no/such/node: no such file or directory")
	if p != ProblemMissingRuntime || d != "node" {
		t.Fatalf("bad interpreter: got %v %q", p, d)
	}
}

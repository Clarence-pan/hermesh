package unsandboxed

import (
	"strings"
	"testing"
	"time"
)

func TestValidateRejectsEmptyCommandOrReason(t *testing.T) {
	if err := Validate(Request{Command: "", Reason: "need host network"}); err == nil || !strings.Contains(err.Error(), "command") {
		t.Fatalf("empty command: %v", err)
	}
	if err := Validate(Request{Command: "   ", Reason: "need host network"}); err == nil {
		t.Fatal("whitespace command should fail")
	}
	if err := Validate(Request{Command: "echo hi", Reason: ""}); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("empty reason: %v", err)
	}
	if err := Validate(Request{Command: "echo hi", Reason: "  \t"}); err == nil {
		t.Fatal("whitespace reason should fail")
	}
	if err := Validate(Request{Command: "echo hi", Reason: "sandbox blocks docker.sock"}); err != nil {
		t.Fatal(err)
	}
}

func TestTimeoutBounds(t *testing.T) {
	d, err := Timeout(Request{})
	if err != nil || d != DefaultTimeout {
		t.Fatalf("default: %v %v", d, err)
	}
	if _, err := Timeout(Request{TimeoutMs: 1000, TimeoutSeconds: 1}); err == nil {
		t.Fatal("both timeouts should fail")
	}
	if _, err := Timeout(Request{TimeoutSeconds: 601}); err == nil {
		t.Fatal("timeout over max should fail")
	}
	d, err = Timeout(Request{TimeoutMs: 1500})
	if err != nil || d != 1500*time.Millisecond {
		t.Fatalf("ms: %v %v", d, err)
	}
}

func TestRunCapturesStdoutAndExit(t *testing.T) {
	res := Run(t.Context(), "echo unsandboxed-ok; echo unsandboxed-err >&2; exit 7", t.TempDir(), 5*time.Second)
	if res.ExitCode != 7 {
		t.Fatalf("exit %d err=%s stderr=%s", res.ExitCode, res.Error, res.Stderr)
	}
	if !strings.Contains(res.Stdout, "unsandboxed-ok") {
		t.Fatalf("stdout %q", res.Stdout)
	}
	if !strings.Contains(res.Stderr, "unsandboxed-err") {
		t.Fatalf("stderr %q", res.Stderr)
	}
	if res.DurationMs < 0 {
		t.Fatalf("duration %d", res.DurationMs)
	}
}

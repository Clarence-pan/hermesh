package claude

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"time"

	"github.com/hermeshai/hermesh/internal/runtime"
)

// TestClaudeCompactSendsControlRequestAndReportsBoundary: Compact sends Claude Code's /compact as
// a control request (not a user message); the compact_boundary line it answers with is a
// context_compacted notice, and the request is answered.
func TestClaudeCompactSendsSlashCommandAndReportsBoundary(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the fake claude is a POSIX shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-claude.sh")
	script := `#!/bin/sh
echo '{"type":"system","subtype":"init","session_id":"claude_sess_1","model":"claude-sonnet-4-6"}'
while IFS= read -r line; do
  case "$line" in
    *'"subtype":"initialize"'*)
      echo '{"type":"control_response","response":{"subtype":"success","request_id":"hermesh-init","response":{}}}'
      ;;
    *'"subtype":"compact"'*)
      req_id=$(printf '%s' "$line" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p')
      echo "{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":\"$req_id\",\"response\":{}}}"
      echo '{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"manual","pre_tokens":12000}}'
      ;;
    *'"type":"user"'*)
      echo '{"type":"result","subtype":"success","usage":{"input_tokens":10,"output_tokens":5}}'
      ;;
  esac
done
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	drv := &Driver{Binary: bin}
	sess, err := drv.StartSession(ctx, runtime.StartSpec{SessionID: "s_test", Workdir: dir})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer sess.Close()
	compacter, ok := sess.(runtime.Compacter)
	if !ok {
		t.Fatal("the Claude session is not a runtime.Compacter")
	}
	if err := compacter.Compact(ctx); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	var noticed bool
	deadline := time.After(5 * time.Second)
	for !noticed {
		select {
		case ev := <-sess.Events():
			if ev.Kind == runtime.EventNotice && ev.ErrorCode == "context_compacted" {
				noticed = true
			}
		case <-deadline:
			t.Fatal("no context_compacted notice for the compact_boundary line")
		}
	}
}

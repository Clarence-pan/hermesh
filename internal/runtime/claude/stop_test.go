package claude

import (
	"context"
	"testing"
	"time"

	"github.com/hermeshai/hermesh/internal/runtime"
)

// What Claude Code 2.1.355 says of a turn its owner stops, in the middle of a command and of its words: an error.
func TestStoppedTurnIsNotAFailure(t *testing.T) {
	for _, result := range []string{
		`{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_tools","stop_reason":"tool_use","errors":["[ede_diagnostic] result_type=user last_content_type=n/a stop_reason=tool_use"]}`,
		`{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_streaming","stop_reason":null,"errors":["[ede_diagnostic] result_type=user last_content_type=n/a stop_reason=null"]}`,
	} {
		dir, bin := writeFakeClaude(t, `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"subtype":"interrupt"'*) echo '`+result+`' ;;
    *'"type":"user"'*) echo '{"type":"user","isReplay":true,"uuid":"u1","message":{"role":"user","content":"go"}}' ;;
  esac
done
`)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sess, err := (&Driver{Binary: bin}).StartSession(ctx, runtime.StartSpec{SessionID: "s_stop", Workdir: dir})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Close()
		if err := sess.StartTurn(ctx, runtime.TurnInput{RunID: "r1", Prompt: "go"}); err != nil {
			t.Fatal(err)
		}
		if err := sess.Interrupt(ctx); err != nil {
			t.Fatal(err)
		}
		for ended := false; !ended; {
			select {
			case ev := <-sess.Events():
				if ended = ev.Kind == runtime.EventTurnInterrupted; ev.Kind == runtime.EventTurnFailed {
					t.Fatalf("a stop is told as a failure: %s", ev.ErrorMessage)
				}
			case <-ctx.Done():
				t.Fatal("the turn did not end")
			}
		}
	}
}

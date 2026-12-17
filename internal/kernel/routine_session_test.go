package kernel

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/runtime"
	"github.com/hermeshai/hermesh/internal/runtime/scripted"
)

func openRoutineEngine(t *testing.T) *Engine {
	t.Helper()
	eng, err := Open(Config{
		DataDir:         t.TempDir(),
		MachineID:       "m_test",
		Drivers:         map[string]runtime.Driver{"scripted": scripted.NewDriver()},
		IncludeScripted: true,
		IdleTTL:         time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	return eng
}

func TestScheduledTaskAppearsWhileItRunsAndStaysMarked(t *testing.T) {
	eng := openRoutineEngine(t)
	ctx := context.Background()
	owner := OwnerPrincipal("dev_owner", "Owner")
	start := RoutineNote{Phase: "started", RunID: "run_1", RoutineID: "r_1", Name: "早报", HerSession: "her-sess-1"}
	if err := eng.SyncRoutineRun(ctx, start); err != nil {
		t.Fatal(err)
	}
	// 再来一次不能多出一条。
	if err := eng.SyncRoutineRun(ctx, start); err != nil {
		t.Fatal(err)
	}
	list, err := eng.ListAllSessions(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("sessions = %d, want 1", len(list))
	}
	s := list[0]
	if s.Title != "早报" || s.Status != sessionv1.SessionStatus_SESSION_STATUS_RUNNING {
		t.Fatalf("session = %q %v", s.Title, s.Status)
	}
	if s.GetLineage().GetRelationship() != routineRelationship || s.Agent == "her" {
		t.Fatalf("lineage/agent = %q %q", s.GetLineage().GetRelationship(), s.Agent)
	}
	if eng.SessionOfNative(routineDriver, "run_1") != s.SessionId {
		t.Fatal("run id does not find the session")
	}

	ev, _ := json.Marshal(map[string]any{
		"type": "tool_started", "call_id": "c1", "name": "read", "title": "read notes.md",
	})
	if err := eng.SyncRoutineRun(ctx, RoutineNote{Phase: "event", RunID: "run_1", Name: "早报", Event: ev}); err != nil {
		t.Fatal(err)
	}
	got, err := eng.st.Session(s.SessionId)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetProgress().GetCurrentTool() != "read notes.md" {
		t.Fatalf("current tool = %q", got.GetProgress().GetCurrentTool())
	}
	items, err := eng.st.TurnItems(s.SessionId)
	if err != nil {
		t.Fatal(err)
	}
	var tool *sessionv1.TurnItem
	for _, it := range items {
		if it.ToolName == "read" {
			tool = it
		}
	}
	if tool == nil || tool.Status != "running" {
		t.Fatalf("tool item = %+v", tool)
	}

	tr, _ := json.Marshal([]any{
		map[string]any{"type": "message", "message_id": "a1", "message": map[string]any{
			"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "done"}},
		}},
		map[string]any{"type": "tool_result", "call_id": "c1", "result": map[string]any{
			"tool_name": "read", "is_error": false, "content": []any{map[string]any{"type": "text", "text": "hello"}},
		}},
	})
	if err := eng.SyncRoutineRun(ctx, RoutineNote{
		Phase: "ended", RunID: "run_1", Name: "早报", Outcome: "quiet", Summary: "nothing to report", Transcript: tr,
	}); err != nil {
		t.Fatal(err)
	}
	got, err = eng.st.Session(s.SessionId)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != sessionv1.SessionStatus_SESSION_STATUS_IDLE || got.GetLineage().GetRelationship() != routineRelationship {
		t.Fatalf("after end: %v %q", got.Status, got.GetLineage().GetRelationship())
	}
	list, err = eng.ListAllSessions(false)
	if err != nil || len(list) != 1 {
		t.Fatalf("still listed: %d %v", len(list), err)
	}
	items, _ = eng.st.TurnItems(s.SessionId)
	var reply, doneTool bool
	for _, it := range items {
		if it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_ASSISTANT_MESSAGE && it.Text == "done" {
			reply = true
		}
		if it.ToolName == "read" && it.Status == "completed" && it.Output == "hello" {
			doneTool = true
		}
	}
	if !reply || !doneTool {
		t.Fatalf("transcript not applied: reply=%v tool=%v items=%d", reply, doneTool, len(items))
	}

	_, err = eng.DispatchMessage(ctx, owner, &sessionv1.DispatchMessageRequest{SessionId: s.SessionId, Text: "hello"})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("dispatch = %v", err)
	}

	// 结束后迟到的 started 不能把它标回进行中。
	if err := eng.SyncRoutineRun(ctx, start); err != nil {
		t.Fatal(err)
	}
	got, _ = eng.st.Session(s.SessionId)
	if got.Status != sessionv1.SessionStatus_SESSION_STATUS_IDLE {
		t.Fatalf("revived: %v", got.Status)
	}
}

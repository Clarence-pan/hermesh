package herhost

import (
	"encoding/json"
	"testing"
)

func TestDecodeRoutineEvent(t *testing.T) {
	raw := []byte(`{"type":"routine_started","run_id":"run_1","routine_id":"r_1","name":"早报","session_id":"hs1"}`)
	note, ok := decodeRoutineEvent(raw)
	if !ok || note.Phase != "started" || note.RunID != "run_1" || note.Name != "早报" || note.HerSession != "hs1" {
		t.Fatalf("started = %+v ok=%v", note, ok)
	}
	inner, _ := json.Marshal(map[string]any{"type": "tool_started", "call_id": "c1", "name": "read"})
	wrapped, _ := json.Marshal(map[string]any{"type": "routine_event", "run_id": "run_1", "event": json.RawMessage(inner)})
	note, ok = decodeRoutineEvent(wrapped)
	if !ok || note.Phase != "event" || string(note.Event) == "" {
		t.Fatalf("event = %+v", note)
	}
	note, ok = decodeRoutineEvent([]byte(`{"type":"routine_ended","run_id":"run_1","outcome":"quiet","summary":"none"}`))
	if !ok || note.Phase != "ended" || note.Outcome != "quiet" || note.Summary != "none" {
		t.Fatalf("ended = %+v", note)
	}
	if _, ok := decodeRoutineEvent([]byte(`{"type":"idle"}`)); ok {
		t.Fatal("idle is not a routine event")
	}
}

package herreflect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScanFiltersTimeAndRedacts(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "20261220T010101-old.jsonl")
	newer := filepath.Join(dir, "20261220T120000-new.jsonl")
	writeLog(t, old, "old", "2026-12-20T01:01:01Z", "hello old")
	writeLog(t, newer, "new", "2026-12-20T12:00:00Z", "tool failed api_key=sk-secretvalue99")

	since := time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)
	got, err := Scan(home, Options{Since: since, Until: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if got.ScannedFiles != 2 {
		t.Fatalf("scanned %d", got.ScannedFiles)
	}
	if len(got.Sessions) != 1 || got.Sessions[0].ID != "new" {
		t.Fatalf("sessions %+v", got.Sessions)
	}
	if strings.Contains(got.Sessions[0].Excerpt, "sk-secretvalue99") {
		t.Fatalf("secret leaked: %s", got.Sessions[0].Excerpt)
	}
	if got.Sessions[0].ToolFailures == 0 {
		t.Fatal("expected tool failure count")
	}
}

func TestParseStreamLineReadsHerEvents(t *testing.T) {
	note, ok := ParseStreamLine([]byte(`{"seq":1,"ts":1,"type":"message_delta","message_id":"m","delta":{"type":"thinking","index":0,"text":"look at failures"}}`))
	if !ok || note.Kind != "thinking" || note.Text != "look at failures" {
		t.Fatalf("thinking %+v ok=%v", note, ok)
	}
	note, ok = ParseStreamLine([]byte(`{"seq":2,"ts":2,"type":"tool_started","call_id":"c","name":"read","args":{}}`))
	if !ok || note.ToolName != "read" || note.ToolStatus != "running" {
		t.Fatalf("tool %+v ok=%v", note, ok)
	}
	note, ok = ParseStreamLine([]byte(`{"seq":3,"ts":3,"type":"task_completed","task_id":"t","usage":{},"last_message":"# report"}`))
	if !ok || note.Report != "# report" {
		t.Fatalf("report %+v ok=%v", note, ok)
	}
}

func TestWatermarkRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := SaveWatermark(dir, Watermark{LastScanAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), LastSessionCount: 3}); err != nil {
		t.Fatal(err)
	}
	w, err := LoadWatermark(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.LastSessionCount != 3 || w.LastScanAt.IsZero() {
		t.Fatalf("%+v", w)
	}
}

func writeLog(t *testing.T, path, id, ts, text string) {
	t.Helper()
	body := `{"type":"session","version":2,"id":"` + id + `","created_at":"` + ts + `","cwd":"/tmp/p","her_version":"0"}` + "\n" +
		`{"id":"e1","parent":null,"ts":"` + ts + `","type":"message","message":{"role":"user","content":"` + text + `"}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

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

func TestScanRedactsTitleAndCwd(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "titled.jsonl")
	ghp := "ghp_" + "abcdefghijklmnopqrstuvwxyz1234"
	aws := "AKIA" + "IOSFODNN7EXAMPLE"
	body := `{"type":"session","version":2,"id":"titled","created_at":"2026-12-20T12:00:00Z","cwd":"/tmp/proj?token=` + ghp + `","her_version":"0"}` + "\n" +
		`{"id":"e1","parent":null,"ts":"2026-12-20T12:00:00Z","type":"title","title":"debug ` + aws + `"}` + "\n" +
		`{"id":"e2","parent":null,"ts":"2026-12-20T12:00:01Z","type":"message","message":{"role":"user","content":"hello"}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Scan(home, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sessions) != 1 {
		t.Fatalf("sessions %+v", got.Sessions)
	}
	if strings.Contains(got.Sessions[0].Title, aws) {
		t.Fatalf("title leaked: %s", got.Sessions[0].Title)
	}
	if strings.Contains(got.Sessions[0].Cwd, ghp) {
		t.Fatalf("cwd leaked: %s", got.Sessions[0].Cwd)
	}
}

func TestScanSkipsSessionSymlinkOutsideRoot(t *testing.T) {
	home := t.TempDir()
	sessions := filepath.Join(home, "sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.jsonl")
	writeLog(t, outside, "leaked", "2026-12-20T12:00:00Z", "token=super-secret-value")
	link := filepath.Join(sessions, "escape.jsonl")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(sessions, "ok.jsonl")
	writeLog(t, inside, "ok", "2026-12-20T12:00:00Z", "hello")

	got, err := Scan(home, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got.Sessions {
		if s.ID == "leaked" {
			t.Fatalf("followed symlink outside sessions: %+v", s)
		}
	}
	if len(got.Sessions) != 1 || got.Sessions[0].ID != "ok" {
		t.Fatalf("sessions %+v", got.Sessions)
	}
}

func TestCorpusMarkdownOmitsHomeAndAbsolutePaths(t *testing.T) {
	ghp := "ghp_" + "abcdefghijklmnopqrstuvwxyz1234"
	aws := "AKIA" + "IOSFODNN7EXAMPLE"
	md := CorpusMarkdown([]EnvScan{{
		MachineID: "m1",
		Name:      "laptop",
		Result: Result{
			HerHome:      "/home/alice/.her",
			ScannedFiles: 1,
			Sessions: []Session{{
				ID:      "s1",
				Path:    "sessions/s1.jsonl",
				Title:   "token " + ghp,
				Cwd:     "/home/alice/project",
				Excerpt: "aws " + aws,
			}},
		},
	}})
	for _, leak := range []string{"/home/alice/.her", ghp, aws} {
		if strings.Contains(md, leak) {
			t.Fatalf("corpus leaked %q:\n%s", leak, md)
		}
	}
	if strings.Contains(md, "her home:") {
		t.Fatalf("corpus still names her home:\n%s", md)
	}
	if !strings.Contains(md, "sessions/s1.jsonl") {
		t.Fatalf("relative path missing:\n%s", md)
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

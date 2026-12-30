package diskmon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	if cfg.IntervalSeconds != want.IntervalSeconds || cfg.WarningBytes != want.WarningBytes || cfg.CriticalBytes != want.CriticalBytes {
		t.Fatalf("defaults: %+v", cfg)
	}
}

func TestLoadPartialAndZeroDisables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hermeshd.toml")
	body := "[workspace]\nunique_dirs = true\n\n[disk]\ninterval_seconds = 10\nwarning_bytes = 0\nwarning_percent = 8\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IntervalSeconds != 10 {
		t.Fatalf("interval %d", cfg.IntervalSeconds)
	}
	if cfg.WarningBytes != 0 {
		t.Fatalf("warning bytes should stay 0, got %d", cfg.WarningBytes)
	}
	if cfg.WarningPercent != 8 {
		t.Fatalf("warning percent %v", cfg.WarningPercent)
	}
	if cfg.CriticalBytes != DefaultCriticalBytes {
		t.Fatalf("critical bytes default %d", cfg.CriticalBytes)
	}
}

func TestSaveKeepsOtherSections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hermeshd.toml")
	if err := os.WriteFile(path, []byte("[workspace]\nunique_dirs = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Defaults()
	cfg.IntervalSeconds = 60
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, p := range []string{"[workspace]", "[disk]", "interval_seconds"} {
		if !strings.Contains(text, p) {
			t.Fatalf("saved missing %s:\n%s", p, text)
		}
	}
}

package diskmon

import "testing"

func TestEvaluateThresholds(t *testing.T) {
	cfg := Defaults()
	gb := uint64(1 << 30)
	total := 100 * gb

	cases := []struct {
		name string
		free uint64
		cfg  Config
		want Severity
	}{
		{"ok", 20 * gb, cfg, SeverityOK},
		{"warning by bytes", 4 * gb, cfg, SeverityWarning},
		{"warning by percent", 4 * gb, Config{WarningBytes: 0, WarningPercent: 5, CriticalBytes: 0, CriticalPercent: 3, IntervalSeconds: 30}, SeverityWarning},
		{"critical by bytes", 2 * gb, cfg, SeverityCritical},
		{"critical by percent", 2 * gb, Config{WarningBytes: 0, WarningPercent: 5, CriticalBytes: 0, CriticalPercent: 3, IntervalSeconds: 30}, SeverityCritical},
		{"recover to ok", 20 * gb, cfg, SeverityOK},
		{"disabled thresholds", 1 * gb, Config{IntervalSeconds: 30}, SeverityOK},
		{"percent only critical", 2 * gb, Config{WarningPercent: 5, CriticalPercent: 3, IntervalSeconds: 30}, SeverityCritical},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useTotal := total
			if c.name == "warning by percent" || c.name == "critical by percent" || c.name == "percent only critical" {
				// 4 GiB / 100 GiB = 4% → warning; 2% → critical
				useTotal = 100 * gb
			}
			if got := Evaluate(c.free, useTotal, c.cfg); got != c.want {
				t.Fatalf("Evaluate(%d, %d) = %s, want %s", c.free, useTotal, got, c.want)
			}
		})
	}

	// 刚好回到警告线以上：5 GiB 且 10% 应为 OK（默认是 < 5 GiB 或 < 5%）。
	if got := Evaluate(5*gb, 50*gb, cfg); got != SeverityOK {
		t.Fatalf("recovery at exact threshold: %s", got)
	}
}

func TestEvaluatePrefersCritical(t *testing.T) {
	cfg := Defaults()
	if got := Evaluate(1<<30, 10<<30, cfg); got != SeverityCritical {
		t.Fatalf("got %s", got)
	}
}

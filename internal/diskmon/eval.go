package diskmon

import "fmt"

// Severity 是磁盘剩余空间的两级告警。
type Severity string

const (
	SeverityOK       Severity = "ok"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// Snapshot 是一次检查的结果，给状态同步和拒绝创建工作树用。
type Snapshot struct {
	Severity        Severity
	FreeBytes       uint64
	TotalBytes      uint64
	FreePercent     float64
	Path            string
	Mount           string
	WorktreeBlocked bool
	Thresholds      Config
}

// Evaluate 按绝对剩余量和百分比判定等级。某一项阈值为 0 时跳过该项。
func Evaluate(free, total uint64, cfg Config) Severity {
	cfg = cfg.normalized()
	pct := percent(free, total)
	if hit(free, pct, cfg.CriticalBytes, cfg.CriticalPercent) {
		return SeverityCritical
	}
	if hit(free, pct, cfg.WarningBytes, cfg.WarningPercent) {
		return SeverityWarning
	}
	return SeverityOK
}

func hit(free uint64, pct float64, bytes uint64, percentLimit float64) bool {
	if bytes > 0 && free < bytes {
		return true
	}
	if percentLimit > 0 && pct < percentLimit {
		return true
	}
	return false
}

func percent(free, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(free) * 100 / float64(total)
}

func worse(a, b Severity) Severity {
	rank := func(s Severity) int {
		switch s {
		case SeverityCritical:
			return 2
		case SeverityWarning:
			return 1
		default:
			return 0
		}
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

// FormatBytes 把字节数写成一位小数的 GiB，给错误信息和日志用。
func FormatBytes(n uint64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// RefuseMessage 是临界空间时拒绝创建工作树的说明。
func RefuseMessage(s Snapshot) string {
	th := s.Thresholds.normalized()
	return fmt.Sprintf(
		"cannot create a new worktree: disk space is critically low on %s (%s free, %.1f%% of %s). Critical threshold is %s or %.1f%%. Free disk space or clean up old worktrees, then try again.",
		displayPath(s),
		FormatBytes(s.FreeBytes),
		s.FreePercent,
		FormatBytes(s.TotalBytes),
		FormatBytes(th.CriticalBytes),
		th.CriticalPercent,
	)
}

func displayPath(s Snapshot) string {
	if s.Mount != "" {
		return s.Mount
	}
	if s.Path != "" {
		return s.Path
	}
	return "this disk"
}

package diskmon

import (
	"context"
	"sync"
	"time"
)

// Monitor 按配置间隔检查若干路径，变化时回调。
type Monitor struct {
	paths    func() []string
	onChange func(Snapshot)

	mu   sync.Mutex
	last Snapshot
	have bool
}

// NewMonitor 构造监视器。paths 每次检查时再取，以便工作树目录变化后仍覆盖到。
func NewMonitor(paths func() []string, onChange func(Snapshot)) *Monitor {
	return &Monitor{paths: paths, onChange: onChange}
}

// Last 返回最近一次成功的快照。
func (m *Monitor) Last() (Snapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last, m.have
}

// Check 立刻检查一次；等级或剩余空间变化时通知。
func (m *Monitor) Check() (Snapshot, bool) {
	cfg := Current()
	var paths []string
	if m.paths != nil {
		paths = m.paths()
	}
	snap, ok := CheckPaths(paths, cfg)
	if !ok {
		return Snapshot{}, false
	}
	m.mu.Lock()
	changed := !m.have || snapshotChanged(m.last, snap)
	m.last = snap
	m.have = true
	cb := m.onChange
	m.mu.Unlock()
	if changed && cb != nil {
		cb(snap)
	}
	return snap, true
}

func snapshotChanged(a, b Snapshot) bool {
	return a.Severity != b.Severity || a.FreeBytes != b.FreeBytes || a.TotalBytes != b.TotalBytes ||
		a.Path != b.Path || a.Mount != b.Mount || a.WorktreeBlocked != b.WorktreeBlocked ||
		a.Thresholds.IntervalSeconds != b.Thresholds.IntervalSeconds ||
		a.Thresholds.WarningBytes != b.Thresholds.WarningBytes ||
		a.Thresholds.WarningPercent != b.Thresholds.WarningPercent ||
		a.Thresholds.CriticalBytes != b.Thresholds.CriticalBytes ||
		a.Thresholds.CriticalPercent != b.Thresholds.CriticalPercent
}

// Run 先检查一次，再按当前间隔循环，直到 ctx 结束。间隔每次从配置重读。
func (m *Monitor) Run(ctx context.Context) {
	m.Check()
	for {
		wait := Current().Interval()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			m.Check()
		}
	}
}

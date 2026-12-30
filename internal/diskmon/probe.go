package diskmon

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Probe 读取 path 所在文件系统的剩余/总字节和挂载点。测试可替换。
type Probe func(path string) (free, total uint64, mount string, ok bool)

var (
	probeMu sync.RWMutex
	probe   Probe = liveProbe
)

// SetProbe 替换探测函数；传 nil 恢复系统调用。测试用。
func SetProbe(p Probe) {
	probeMu.Lock()
	defer probeMu.Unlock()
	if p == nil {
		probe = liveProbe
		return
	}
	probe = p
}

func currentProbe() Probe {
	probeMu.RLock()
	defer probeMu.RUnlock()
	return probe
}

func liveProbe(path string) (free, total uint64, mount string, ok bool) {
	if free, total, ok = envOverride(); ok {
		return free, total, path, true
	}
	return statSpace(path)
}

// envOverride 让演示和截图能固定剩余空间，而不用真的填满磁盘。
func envOverride() (free, total uint64, ok bool) {
	fs := strings.TrimSpace(os.Getenv("HERMESH_DISK_FREE_BYTES"))
	ts := strings.TrimSpace(os.Getenv("HERMESH_DISK_TOTAL_BYTES"))
	if fs == "" {
		return 0, 0, false
	}
	free, err := strconv.ParseUint(fs, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	total = free
	if ts != "" {
		if n, err := strconv.ParseUint(ts, 10, 64); err == nil && n > 0 {
			total = n
		}
	}
	if total < free {
		total = free
	}
	return free, total, true
}

// Nearest 从 path 向上找到第一个存在的目录再探测。
func Nearest(path string) (free, total uint64, mount, used string, ok bool) {
	if path == "" {
		return 0, 0, "", "", false
	}
	cur := filepath.Clean(path)
	if abs, err := filepath.Abs(cur); err == nil {
		cur = abs
	}
	for {
		if _, err := os.Stat(cur); err == nil {
			free, total, mount, ok = currentProbe()(cur)
			return free, total, mount, cur, ok
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return 0, 0, "", "", false
		}
		cur = parent
	}
}

// CheckPaths 检查若干路径，按挂载点去重，返回最严重的那一块盘。
func CheckPaths(paths []string, cfg Config) (Snapshot, bool) {
	cfg = cfg.normalized()
	seen := map[string]bool{}
	var best Snapshot
	found := false
	for _, p := range paths {
		free, total, mount, used, ok := Nearest(p)
		if !ok {
			continue
		}
		key := mount
		if key == "" {
			key = used
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		snap := Snapshot{
			FreeBytes:   free,
			TotalBytes:  total,
			FreePercent: percent(free, total),
			Path:        used,
			Mount:       mount,
			Thresholds:  cfg,
		}
		snap.Severity = Evaluate(free, total, cfg)
		snap.WorktreeBlocked = snap.Severity == SeverityCritical
		if !found {
			best = snap
			found = true
			continue
		}
		if snap.Severity != best.Severity {
			if worse(best.Severity, snap.Severity) == snap.Severity {
				best = snap
			}
			continue
		}
		if snap.FreeBytes < best.FreeBytes {
			best = snap
		}
	}
	return best, found
}

// GuardNewWorktree 在创建新工作树前做一次即时检查，避免轮询间隔里的空窗。
func GuardNewWorktree(path string) error {
	cfg := Current()
	free, total, mount, used, ok := Nearest(path)
	if !ok {
		return nil
	}
	snap := Snapshot{
		FreeBytes:   free,
		TotalBytes:  total,
		FreePercent: percent(free, total),
		Path:        used,
		Mount:       mount,
		Thresholds:  cfg,
	}
	snap.Severity = Evaluate(free, total, cfg)
	snap.WorktreeBlocked = snap.Severity == SeverityCritical
	if snap.WorktreeBlocked {
		return errCritical(snap)
	}
	return nil
}

type criticalError struct{ msg string }

func (e criticalError) Error() string { return e.msg }

func errCritical(s Snapshot) error { return criticalError{msg: RefuseMessage(s)} }

package machine

import (
	"context"

	machinev1 "github.com/hermeshai/hermesh/gen/go/hermesh/machine/v1"
	"github.com/hermeshai/hermesh/internal/diskmon"
)

func (n *Machine) diskPaths() []string {
	paths := []string{n.worktreeRoot(), n.cfg.DataDir}
	if n.sessions != nil {
		// scratch 与数据目录通常同盘，CheckPaths 会按挂载点去重。
		paths = append(paths, n.cfg.DataDir)
	}
	return paths
}

func (n *Machine) startDiskMonitor(ctx context.Context) {
	n.diskMon = diskmon.NewMonitor(n.diskPaths, func(diskmon.Snapshot) {
		n.notifyStateChanged()
	})
	go n.diskMon.Run(ctx)
}

func (n *Machine) diskSnapshot() (diskmon.Snapshot, bool) {
	if n.diskMon != nil {
		if snap, ok := n.diskMon.Last(); ok {
			return snap, true
		}
		return n.diskMon.Check()
	}
	return diskmon.CheckPaths(n.diskPaths(), diskmon.Current())
}

func diskStatusProto(s diskmon.Snapshot) *machinev1.DiskSpaceStatus {
	return &machinev1.DiskSpaceStatus{
		Severity:        severityProto(s.Severity),
		FreeBytes:       s.FreeBytes,
		TotalBytes:      s.TotalBytes,
		FreePercent:     s.FreePercent,
		Path:            s.Path,
		Mount:           s.Mount,
		WorktreeBlocked: s.WorktreeBlocked,
		Thresholds: &machinev1.DiskSpaceThresholds{
			IntervalSeconds: uint32(s.Thresholds.IntervalSeconds),
			WarningBytes:    s.Thresholds.WarningBytes,
			WarningPercent:  s.Thresholds.WarningPercent,
			CriticalBytes:   s.Thresholds.CriticalBytes,
			CriticalPercent: s.Thresholds.CriticalPercent,
		},
	}
}

func severityProto(s diskmon.Severity) machinev1.DiskSpaceSeverity {
	switch s {
	case diskmon.SeverityCritical:
		return machinev1.DiskSpaceSeverity_DISK_SPACE_SEVERITY_CRITICAL
	case diskmon.SeverityWarning:
		return machinev1.DiskSpaceSeverity_DISK_SPACE_SEVERITY_WARNING
	case diskmon.SeverityOK:
		return machinev1.DiskSpaceSeverity_DISK_SPACE_SEVERITY_OK
	default:
		return machinev1.DiskSpaceSeverity_DISK_SPACE_SEVERITY_UNSPECIFIED
	}
}

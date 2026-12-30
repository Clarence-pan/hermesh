package kernel

import (
	"connectrpc.com/connect"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/diskmon"
)

// GetDiskMonitorSettings 读 hermeshd.toml 的 [disk]。
func (e *Engine) GetDiskMonitorSettings() (*sessionv1.DiskMonitorSettings, error) {
	cfg, err := diskmon.Load(diskmon.ConfigPath())
	if err != nil {
		return nil, err
	}
	return diskSettingsFrom(cfg), nil
}

// SetDiskMonitorSettings 写回检查间隔和两级阈值。
func (e *Engine) SetDiskMonitorSettings(in *sessionv1.DiskMonitorSettings) (*sessionv1.DiskMonitorSettings, error) {
	cfg := diskmon.Defaults()
	if in != nil {
		if in.GetIntervalSeconds() > 0 {
			cfg.IntervalSeconds = int(in.GetIntervalSeconds())
		}
		cfg.WarningBytes = in.GetWarningBytes()
		cfg.WarningPercent = in.GetWarningPercent()
		cfg.CriticalBytes = in.GetCriticalBytes()
		cfg.CriticalPercent = in.GetCriticalPercent()
		// 客户端若把阈值全留 0，当作恢复默认，避免误关全部检查。
		if in.GetWarningBytes() == 0 && in.GetWarningPercent() == 0 && in.GetCriticalBytes() == 0 && in.GetCriticalPercent() == 0 && in.GetIntervalSeconds() == 0 {
			cfg = diskmon.Defaults()
		}
	}
	if err := diskmon.Save(diskmon.ConfigPath(), cfg); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	diskmon.Invalidate()
	return e.GetDiskMonitorSettings()
}

func diskSettingsFrom(cfg diskmon.Config) *sessionv1.DiskMonitorSettings {
	return &sessionv1.DiskMonitorSettings{
		IntervalSeconds: uint32(cfg.IntervalSeconds),
		WarningBytes:    cfg.WarningBytes,
		WarningPercent:  cfg.WarningPercent,
		CriticalBytes:   cfg.CriticalBytes,
		CriticalPercent: cfg.CriticalPercent,
		ConfigPath:      cfg.Path,
	}
}

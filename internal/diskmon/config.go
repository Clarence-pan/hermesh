// Package diskmon 监视 Hermesh 工作树和数据目录所在磁盘的剩余空间。
// Linux、macOS 与 Windows 使用各自的系统调用；阈值与检查间隔写在 hermeshd.toml 的 [disk] 段。
package diskmon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/hermeshai/hermesh/internal/paths"
)

const (
	DefaultIntervalSeconds = 30
	MinIntervalSeconds     = 5
	MaxIntervalSeconds     = 24 * 60 * 60

	DefaultWarningBytes    = 5 << 30 // 5 GiB
	DefaultWarningPercent  = 5.0
	DefaultCriticalBytes   = 3 << 30 // 3 GiB
	DefaultCriticalPercent = 3.0
)

// Config 是 hermeshd.toml 里的 [disk] 段。0 表示关闭对应的那一项检查。
type Config struct {
	IntervalSeconds int     `toml:"interval_seconds"`
	WarningBytes    uint64  `toml:"warning_bytes"`
	WarningPercent  float64 `toml:"warning_percent"`
	CriticalBytes   uint64  `toml:"critical_bytes"`
	CriticalPercent float64 `toml:"critical_percent"`
	Path            string  `toml:"-"`
}

type fileRoot struct {
	Disk *fileSection `toml:"disk"`
}

type fileSection struct {
	IntervalSeconds *int     `toml:"interval_seconds"`
	WarningBytes    *uint64  `toml:"warning_bytes"`
	WarningPercent  *float64 `toml:"warning_percent"`
	CriticalBytes   *uint64  `toml:"critical_bytes"`
	CriticalPercent *float64 `toml:"critical_percent"`
}

var (
	cfgMu    sync.Mutex
	cached   Config
	cachedOK bool
)

// ConfigPath 与自动审批、沙箱、工作区共用 hermeshd.toml。
func ConfigPath() string {
	if v := strings.TrimSpace(os.Getenv("HERMESH_CONFIG")); v != "" {
		return v
	}
	return filepath.Join(paths.CLIHome(), "hermeshd.toml")
}

// Defaults 是文件不存在或字段省略时的配置。
func Defaults() Config {
	return Config{
		IntervalSeconds: DefaultIntervalSeconds,
		WarningBytes:    DefaultWarningBytes,
		WarningPercent:  DefaultWarningPercent,
		CriticalBytes:   DefaultCriticalBytes,
		CriticalPercent: DefaultCriticalPercent,
	}
}

// Load 读取 path。文件不存在等于默认值；字段省略保留默认，显式写 0 则关闭该项。
func Load(path string) (Config, error) {
	cfg := Defaults()
	cfg.Path = path
	if path == "" {
		return cfg, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return Config{}, err
	}
	if st.IsDir() {
		return Config{}, fmt.Errorf("disk config %s is a directory", path)
	}
	var root fileRoot
	if _, err := toml.DecodeFile(path, &root); err != nil {
		return Config{}, fmt.Errorf("parse disk config: %w", err)
	}
	if root.Disk == nil {
		return cfg, nil
	}
	if root.Disk.IntervalSeconds != nil {
		cfg.IntervalSeconds = *root.Disk.IntervalSeconds
	}
	if root.Disk.WarningBytes != nil {
		cfg.WarningBytes = *root.Disk.WarningBytes
	}
	if root.Disk.WarningPercent != nil {
		cfg.WarningPercent = *root.Disk.WarningPercent
	}
	if root.Disk.CriticalBytes != nil {
		cfg.CriticalBytes = *root.Disk.CriticalBytes
	}
	if root.Disk.CriticalPercent != nil {
		cfg.CriticalPercent = *root.Disk.CriticalPercent
	}
	return cfg.normalized(), nil
}

func (c Config) normalized() Config {
	if c.IntervalSeconds <= 0 {
		c.IntervalSeconds = DefaultIntervalSeconds
	}
	if c.IntervalSeconds < MinIntervalSeconds {
		c.IntervalSeconds = MinIntervalSeconds
	}
	if c.IntervalSeconds > MaxIntervalSeconds {
		c.IntervalSeconds = MaxIntervalSeconds
	}
	if c.WarningPercent < 0 {
		c.WarningPercent = 0
	}
	if c.CriticalPercent < 0 {
		c.CriticalPercent = 0
	}
	return c
}

// Interval 是检查周期。
func (c Config) Interval() time.Duration {
	return time.Duration(c.normalized().IntervalSeconds) * time.Second
}

// Current 读缓存的配置；Save 或 Invalidate 之后会重新加载。
func Current() Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if cachedOK {
		return cached
	}
	cfg, err := Load(ConfigPath())
	if err != nil {
		cfg = Defaults()
		cfg.Path = ConfigPath()
	}
	cached = cfg
	cachedOK = true
	return cached
}

// Invalidate 丢掉缓存，下次 Current 重新读文件。
func Invalidate() {
	cfgMu.Lock()
	cachedOK = false
	cfgMu.Unlock()
}

// Save 把 [disk] 写回 toml，并保留文件里已有的其他段。
func Save(path string, cfg Config) error {
	if path == "" {
		return fmt.Errorf("disk config path is empty")
	}
	cfg = cfg.normalized()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	root := keepOtherSections(path, "disk")
	sec := fileSection{
		IntervalSeconds: &cfg.IntervalSeconds,
		WarningBytes:    &cfg.WarningBytes,
		WarningPercent:  &cfg.WarningPercent,
		CriticalBytes:   &cfg.CriticalBytes,
		CriticalPercent: &cfg.CriticalPercent,
	}
	root["disk"] = sec
	var buf strings.Builder
	buf.WriteString("# hermeshd configuration.\n")
	buf.WriteString("# [auto_approval], [sandbox], [workspace] and [disk] share this file.\n\n")
	enc := toml.NewEncoder(&buf)
	if err := enc.Encode(root); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(buf.String()), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	Invalidate()
	return nil
}

func keepOtherSections(path, except string) map[string]any {
	root := map[string]any{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return root
	}
	var keep map[string]any
	if _, err := toml.Decode(string(raw), &keep); err != nil {
		return root
	}
	for k, v := range keep {
		if k != except {
			root[k] = v
		}
	}
	return root
}

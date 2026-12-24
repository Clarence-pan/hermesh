// Package autoapproval 是 hermeshd 里可选的工具审批分类器。
// 总开关默认关闭。配置文件是唯一的持久设置；环境变量只能强制关掉。
package autoapproval

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/hermeshai/hermesh/internal/paths"
)

const (
	ModeOff     = "off"
	ModeShadow  = "shadow"
	ModeEnforce = "enforce"

	DefaultThreshold = 0.90
	// 1500 ms 盖住百炼这类远端的冷 TLS（实测握手约 580–860 ms），又留在 8 秒总预算里。
	DefaultAttemptTimeout = 1500 * time.Millisecond
	DefaultMaxRetries     = 2
	DefaultBudget         = 8 * time.Second
	DefaultFailoverTries  = 3
	DefaultFailoverCool   = time.Hour
	SummaryAttemptTimeout = 5 * time.Second
	minThreshold          = 0.90
)

// AlwaysProtected 不能从配置里删掉。
var AlwaysProtected = []string{"main", "master"}

// Slot 是审批器或摘要器链上的一个模型。密钥只通过环境变量名引用。
type Slot struct {
	Provider  string `toml:"provider" json:"provider"`
	BaseURL   string `toml:"base_url" json:"base_url"`
	APIKeyEnv string `toml:"api_key_env" json:"api_key_env"`
	Model     string `toml:"model" json:"model"`
	// Refused 表示文件里写了明文密钥，这个槽位被丢掉。
	Refused bool `toml:"-" json:"-"`
}

// Config 是已经套上默认值、阈值下限和杀开关之后的有效配置。
type Config struct {
	Mode              string
	FileMode          string
	Threshold         float64
	AttemptTimeout    time.Duration
	MaxRetries        int
	Backoff           []time.Duration
	Budget            time.Duration
	FailoverThreshold int
	FailoverCooldown  time.Duration
	ProtectedBranches []string
	AllowPrefixes     []string
	Judge             []Slot
	Summarizer        []Slot
	KilledByEnv       bool
	Path              string
}

type fileRoot struct {
	AutoApproval *fileSection `toml:"auto_approval"`
}

type fileSection struct {
	Mode                 string     `toml:"mode"`
	Threshold            float64    `toml:"threshold"`
	AttemptTimeoutMS     *int       `toml:"attempt_timeout_ms"`
	MaxRetries           *int       `toml:"max_retries"`
	BackoffMS            []int      `toml:"backoff_ms"`
	BudgetMS             *int       `toml:"budget_ms"`
	FailoverThreshold    *int       `toml:"failover_threshold"`
	FailoverCooldownSecs *int       `toml:"failover_cooldown_secs"`
	ProtectedBranches    []string   `toml:"protected_branches"`
	AllowPrefixes        []string   `toml:"allow_prefixes"`
	Judge                []fileSlot `toml:"judge"`
	Summarizer           []fileSlot `toml:"summarizer"`
}

type fileSlot struct {
	Provider  string `toml:"provider"`
	BaseURL   string `toml:"base_url"`
	APIKeyEnv string `toml:"api_key_env"`
	Model     string `toml:"model"`
	APIKey    string `toml:"api_key,omitempty"`
}

// ConfigPath 是 $HERMESH_CONFIG，否则是 CLI home 下的 hermeshd.toml。
// Linux 上 CLI home 是 $XDG_CONFIG_HOME/hermesh 或 ~/.config/hermesh。
func ConfigPath() string {
	if v := strings.TrimSpace(os.Getenv("HERMESH_CONFIG")); v != "" {
		return v
	}
	return filepath.Join(paths.CLIHome(), "hermeshd.toml")
}

// Defaults 是文件不存在时的配置：功能关闭。
func Defaults() Config {
	return Config{
		Mode:              ModeOff,
		FileMode:          ModeOff,
		Threshold:         DefaultThreshold,
		AttemptTimeout:    DefaultAttemptTimeout,
		MaxRetries:        DefaultMaxRetries,
		Backoff:           []time.Duration{100 * time.Millisecond, 250 * time.Millisecond},
		Budget:            DefaultBudget,
		FailoverThreshold: DefaultFailoverTries,
		FailoverCooldown:  DefaultFailoverCool,
		ProtectedBranches: append([]string{}, AlwaysProtected...),
	}
}

// Load 读取 path。文件不存在等于默认关闭。损坏的文件返回错误，调用方应问人。
func Load(path string) (Config, error) {
	cfg := Defaults()
	cfg.Path = path
	if path == "" {
		cfg.KilledByEnv = killedByEnv()
		if cfg.KilledByEnv {
			cfg.Mode = ModeOff
		}
		return cfg, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg.KilledByEnv = killedByEnv()
			if cfg.KilledByEnv {
				cfg.Mode = ModeOff
			}
			return cfg, nil
		}
		return Config{}, err
	}
	if st.IsDir() {
		return Config{}, fmt.Errorf("auto-approval config %s is a directory", path)
	}
	var root fileRoot
	meta, err := toml.DecodeFile(path, &root)
	if err != nil {
		return Config{}, fmt.Errorf("parse auto-approval config: %w", err)
	}
	if undec := meta.Undecoded(); len(undec) > 0 {
		// 未知键留在文件里，不因此拒绝整份配置。明文 api_key 在槽位上单独处理。
		_ = undec
	}
	if root.AutoApproval != nil {
		applySection(&cfg, root.AutoApproval)
	}
	cfg.KilledByEnv = killedByEnv()
	if cfg.KilledByEnv {
		cfg.Mode = ModeOff
	}
	return cfg, nil
}

func applySection(cfg *Config, sec *fileSection) {
	mode := strings.ToLower(strings.TrimSpace(sec.Mode))
	switch mode {
	case ModeShadow, ModeEnforce, ModeOff:
		cfg.FileMode = mode
		cfg.Mode = mode
	case "":
		cfg.FileMode = ModeOff
		cfg.Mode = ModeOff
	default:
		cfg.FileMode = ModeOff
		cfg.Mode = ModeOff
	}
	if sec.Threshold > 0 {
		cfg.Threshold = sec.Threshold
	}
	if cfg.Threshold < minThreshold {
		cfg.Threshold = minThreshold
	}
	if sec.AttemptTimeoutMS != nil && *sec.AttemptTimeoutMS > 0 {
		cfg.AttemptTimeout = time.Duration(*sec.AttemptTimeoutMS) * time.Millisecond
	}
	if sec.MaxRetries != nil {
		cfg.MaxRetries = *sec.MaxRetries
		if cfg.MaxRetries < 0 {
			cfg.MaxRetries = 0
		}
	}
	if len(sec.BackoffMS) > 0 {
		cfg.Backoff = cfg.Backoff[:0]
		for _, ms := range sec.BackoffMS {
			if ms < 0 {
				ms = 0
			}
			cfg.Backoff = append(cfg.Backoff, time.Duration(ms)*time.Millisecond)
		}
	}
	if sec.BudgetMS != nil && *sec.BudgetMS > 0 {
		cfg.Budget = time.Duration(*sec.BudgetMS) * time.Millisecond
	}
	if sec.FailoverThreshold != nil && *sec.FailoverThreshold > 0 {
		cfg.FailoverThreshold = *sec.FailoverThreshold
	}
	if sec.FailoverCooldownSecs != nil && *sec.FailoverCooldownSecs > 0 {
		cfg.FailoverCooldown = time.Duration(*sec.FailoverCooldownSecs) * time.Second
	}
	cfg.ProtectedBranches = mergeProtected(sec.ProtectedBranches)
	cfg.AllowPrefixes = trimList(sec.AllowPrefixes)
	cfg.Judge = normalizeSlots(sec.Judge, false)
	cfg.Summarizer = normalizeSlots(sec.Summarizer, true)
}

func mergeProtected(extra []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(AlwaysProtected)+len(extra))
	for _, name := range append(append([]string{}, AlwaysProtected...), extra...) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func trimList(in []string) []string {
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func normalizeSlots(in []fileSlot, summarizer bool) []Slot {
	var out []Slot
	for _, s := range in {
		slot := Slot{
			Provider:  strings.ToLower(strings.TrimSpace(s.Provider)),
			BaseURL:   strings.TrimRight(strings.TrimSpace(s.BaseURL), "/"),
			APIKeyEnv: strings.TrimSpace(s.APIKeyEnv),
			Model:     strings.TrimSpace(s.Model),
		}
		if strings.TrimSpace(s.APIKey) != "" {
			slog.Warn("refusing inline api key")
			slot.Refused = true
		}
		if slot.Provider == "bailian" && slot.Model == "" && !slot.Refused {
			// 百炼决策模型的默认 id。调用方仍可钉别的版本。
			slot.Model = "decision-model"
		}
		if slot.Provider == "" || slot.Model == "" || slot.Refused {
			if slot.Refused {
				out = append(out, slot)
			}
			continue
		}
		if !knownProvider(slot.Provider, summarizer) {
			continue
		}
		if slot.BaseURL == "" {
			slot.BaseURL = defaultBase(slot.Provider)
		}
		out = append(out, slot)
	}
	return out
}

func knownProvider(p string, summarizer bool) bool {
	switch p {
	case "typesafe", "openrouter", "systemone", "bailian":
		return !summarizer
	case "openai-compatible":
		return summarizer
	default:
		return false
	}
}

func defaultBase(provider string) string {
	switch provider {
	case "typesafe":
		return "https://api.typesafe.ai"
	case "openrouter":
		return "https://openrouter.ai/api/v1"
	default:
		return ""
	}
}

func killedByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HERMESH_AUTO_APPROVAL"))) {
	case "off", "0", "false":
		return true
	default:
		return false
	}
}

// Enabled 表示 shadow 或 enforce，且没有被环境变量关掉。
func (c Config) Enabled() bool {
	return !c.KilledByEnv && (c.Mode == ModeShadow || c.Mode == ModeEnforce)
}

// LeavesMachine 表示这个槽位的 base URL 不是 loopback。
func (s Slot) LeavesMachine() bool {
	u := strings.ToLower(s.BaseURL)
	return u != "" && !strings.Contains(u, "://127.0.0.1") && !strings.Contains(u, "://localhost") && !strings.Contains(u, "://[::1]")
}

// Save 把配置写回 toml。不写密钥，不写被拒绝的槽位。main 和 master 不重复写进追加名单。
func Save(path string, cfg Config) error {
	if path == "" {
		return fmt.Errorf("auto-approval config path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	mode := cfg.FileMode
	if mode == "" {
		mode = cfg.Mode
	}
	if mode != ModeShadow && mode != ModeEnforce {
		mode = ModeOff
	}
	timeoutMS := int(cfg.AttemptTimeout / time.Millisecond)
	retries := cfg.MaxRetries
	budgetMS := int(cfg.Budget / time.Millisecond)
	failN := cfg.FailoverThreshold
	failCool := int(cfg.FailoverCooldown / time.Second)
	sec := fileSection{
		Mode:                 mode,
		Threshold:            cfg.Threshold,
		AttemptTimeoutMS:     &timeoutMS,
		MaxRetries:           &retries,
		BudgetMS:             &budgetMS,
		FailoverThreshold:    &failN,
		FailoverCooldownSecs: &failCool,
		AllowPrefixes:        cfg.AllowPrefixes,
	}
	if sec.Threshold < minThreshold {
		sec.Threshold = minThreshold
	}
	for _, ms := range cfg.Backoff {
		sec.BackoffMS = append(sec.BackoffMS, int(ms/time.Millisecond))
	}
	always := map[string]bool{"main": true, "master": true}
	for _, b := range cfg.ProtectedBranches {
		if !always[b] {
			sec.ProtectedBranches = append(sec.ProtectedBranches, b)
		}
	}
	for _, s := range cfg.Judge {
		if s.Refused || s.Model == "" {
			continue
		}
		sec.Judge = append(sec.Judge, fileSlot{Provider: s.Provider, BaseURL: s.BaseURL, APIKeyEnv: s.APIKeyEnv, Model: s.Model})
	}
	for _, s := range cfg.Summarizer {
		if s.Refused || s.Model == "" {
			continue
		}
		sec.Summarizer = append(sec.Summarizer, fileSlot{Provider: s.Provider, BaseURL: s.BaseURL, APIKeyEnv: s.APIKeyEnv, Model: s.Model})
	}
	var buf strings.Builder
	buf.WriteString("# hermeshd auto-approval. Secrets stay in the environment.\n")
	buf.WriteString("# HERMESH_AUTO_APPROVAL=off forces this off.\n\n")
	enc := toml.NewEncoder(&buf)
	root := map[string]any{"auto_approval": sec}
	// 同一份 hermeshd.toml 里可能还有 [sandbox]、[workspace]，保存自动审批时不能把它们抹掉。
	if raw, err := os.ReadFile(path); err == nil {
		var keep map[string]any
		if _, err := toml.Decode(string(raw), &keep); err == nil {
			for k, v := range keep {
				if k != "auto_approval" {
					root[k] = v
				}
			}
		}
	}
	if err := enc.Encode(root); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(buf.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

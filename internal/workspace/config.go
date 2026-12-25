// Package workspace 管理临时工作区的目录前缀。
// 新会话在此前缀下各占一个独立子目录；旧的共享 scratch 目录仍给历史会话用。
package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/hermeshai/hermesh/internal/paths"
)

// DefaultPrefix 是未配置时的前缀，保存时保留 ~，运行时再展开。
const DefaultPrefix = "~/.her/workspace"

// Config 是 hermeshd.toml 里的 [workspace] 段。
type Config struct {
	ScratchPrefix string `toml:"scratch_prefix"`
	// UniqueDirs 为 true 时，新临时工作区在前缀下各占独立子目录。默认开启。
	UniqueDirs bool   `toml:"unique_dirs"`
	Path       string `toml:"-"`
}

type fileRoot struct {
	Workspace *fileSection `toml:"workspace"`
}

type fileSection struct {
	ScratchPrefix string `toml:"scratch_prefix"`
	UniqueDirs    *bool  `toml:"unique_dirs"`
}

// ConfigPath 与自动审批、沙箱共用 hermeshd.toml。
func ConfigPath() string {
	if v := strings.TrimSpace(os.Getenv("HERMESH_CONFIG")); v != "" {
		return v
	}
	return filepath.Join(paths.CLIHome(), "hermeshd.toml")
}

// Defaults 是文件不存在或前缀留空时的配置。独立目录默认开启。
func Defaults() Config {
	return Config{ScratchPrefix: DefaultPrefix, UniqueDirs: true}
}

// Load 读取 path。文件不存在或前缀为空，等于默认前缀。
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
		return Config{}, fmt.Errorf("workspace config %s is a directory", path)
	}
	var root fileRoot
	if _, err := toml.DecodeFile(path, &root); err != nil {
		return Config{}, fmt.Errorf("parse workspace config: %w", err)
	}
	if root.Workspace != nil {
		prefix := strings.TrimSpace(root.Workspace.ScratchPrefix)
		if prefix != "" {
			cfg.ScratchPrefix = prefix
		}
		if root.Workspace.UniqueDirs != nil {
			cfg.UniqueDirs = *root.Workspace.UniqueDirs
		}
	}
	return cfg, nil
}

// Save 把 [workspace] 写回 toml，并保留文件里已有的其他段。
// prefix 留空则恢复默认前缀。UniqueDirs 为默认开启且前缀也是默认时，可以不写这一段。
func Save(path string, cfg Config) error {
	if path == "" {
		return fmt.Errorf("workspace config path is empty")
	}
	cleaned, err := NormalizePrefix(cfg.ScratchPrefix)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	root := keepOtherSections(path, "workspace")
	unique := cfg.UniqueDirs
	// 默认开启且前缀留空：整段省略，读回来仍是默认。
	if cleaned != "" || !unique {
		sec := fileSection{ScratchPrefix: cleaned, UniqueDirs: &unique}
		root["workspace"] = sec
	}
	var buf strings.Builder
	buf.WriteString("# hermeshd configuration.\n")
	buf.WriteString("# [auto_approval], [sandbox] and [workspace] share this file.\n\n")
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

// keepOtherSections 读出现有 toml，去掉即将重写的那一段。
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

// NormalizePrefix 整理用户输入。空字符串表示恢复默认。
func NormalizePrefix(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return "", nil
	}
	if strings.ContainsRune(prefix, 0) {
		return "", fmt.Errorf("path contains NUL")
	}
	// 去掉末尾多余的分隔符，根路径除外。
	for len(prefix) > 1 && (strings.HasSuffix(prefix, "/") || strings.HasSuffix(prefix, `\`)) {
		prefix = strings.TrimRight(prefix, `/\`)
	}
	if _, err := ExpandPrefix(prefix, ""); err != nil {
		return "", err
	}
	return prefix, nil
}

// ExpandPrefix 展开 ~、$HOME、${HOME}，并要求结果是绝对路径。
func ExpandPrefix(prefix, home string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = DefaultPrefix
	}
	if strings.ContainsRune(prefix, 0) {
		return "", fmt.Errorf("path contains NUL")
	}
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	home = filepath.Clean(home)
	switch {
	case prefix == "~" || prefix == "$HOME" || prefix == "${HOME}":
		return home, nil
	case strings.HasPrefix(prefix, "~/"):
		return filepath.Clean(filepath.Join(home, prefix[2:])), nil
	case strings.HasPrefix(prefix, `~\`):
		return filepath.Clean(filepath.Join(home, prefix[2:])), nil
	case strings.HasPrefix(prefix, "$HOME/"):
		return filepath.Clean(filepath.Join(home, prefix[len("$HOME/"):])), nil
	case strings.HasPrefix(prefix, `$HOME\`):
		return filepath.Clean(filepath.Join(home, prefix[len(`$HOME\`):])), nil
	case strings.HasPrefix(prefix, "${HOME}/"):
		return filepath.Clean(filepath.Join(home, prefix[len("${HOME}/"):])), nil
	case strings.HasPrefix(prefix, `${HOME}\`):
		return filepath.Clean(filepath.Join(home, prefix[len(`${HOME}\`):])), nil
	case strings.HasPrefix(prefix, "~"):
		return "", fmt.Errorf("unsupported home form %q", prefix)
	}
	if !filepath.IsAbs(prefix) {
		return "", fmt.Errorf("path must be absolute, ~, or $HOME: %s", prefix)
	}
	return filepath.Clean(prefix), nil
}

// EnsureIsolatedForTest 在 go test 里把配置指到临时目录，避免会话写进真实家目录。
func EnsureIsolatedForTest() {
	if !testing.Testing() {
		return
	}
	isolateOnce.Do(func() {
		if strings.TrimSpace(os.Getenv("HERMESH_CONFIG")) != "" {
			return
		}
		dir, err := os.MkdirTemp("", "hermesh-test-workspace")
		if err != nil {
			panic(err)
		}
		if err := IsolateForTest(dir); err != nil {
			panic(err)
		}
	})
}

var isolateOnce sync.Once

// Current 返回当前配置，文件变化后自动重读。
func Current() Config {
	EnsureIsolatedForTest()
	path := ConfigPath()
	st, err := os.Stat(path)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if err == nil && path == cachePath && !st.ModTime().After(cacheMtime) && cacheCfg.Path != "" {
		return cacheCfg
	}
	cfg, loadErr := Load(path)
	if loadErr != nil {
		return Defaults()
	}
	cacheCfg = cfg
	cachePath = path
	if err == nil {
		cacheMtime = st.ModTime()
	} else {
		cacheMtime = time.Time{}
	}
	return cfg
}

// CurrentExpandedPrefix 返回展开后的前缀目录。
func CurrentExpandedPrefix() (string, error) {
	p, err := ExpandPrefix(Current().ScratchPrefix, "")
	if err != nil {
		return "", err
	}
	return isolateHomePrefixForTest(p), nil
}

// isolateHomePrefixForTest 避免测试把会话目录写进真实的 ~/.her/workspace。
// 分享用例会用空请求调用 SetScratchWorkspace，把隔离配置改回默认前缀。
func isolateHomePrefixForTest(prefix string) string {
	if !testing.Testing() {
		return prefix
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return prefix
	}
	clean := filepath.Clean(prefix)
	def := filepath.Join(filepath.Clean(home), ".her", "workspace")
	if clean != def && !strings.HasPrefix(clean, def+string(os.PathSeparator)) {
		return prefix
	}
	testHomePrefixOnce.Do(func() {
		dir, err := os.MkdirTemp("", "hermesh-test-home-workspace")
		if err != nil {
			panic(err)
		}
		testHomePrefix = filepath.Join(dir, "workspace")
	})
	return testHomePrefix
}

var (
	testHomePrefixOnce sync.Once
	testHomePrefix     string
)

// Invalidate 丢掉缓存，下次 Current 重新读盘。
func Invalidate() {
	cacheMu.Lock()
	cacheMtime = time.Time{}
	cacheCfg = Config{}
	cachePath = ""
	cacheMu.Unlock()
}

var (
	cacheMu    sync.Mutex
	cacheCfg   Config
	cachePath  string
	cacheMtime time.Time
)

// scratchNameMax 是默认临时工作区目录名的最大长度。
const scratchNameMax = 12

// scratchNamePrefix 是默认可读前缀，后面接 8 位十六进制，总长正好 12。
const scratchNamePrefix = "tmp-"

// scratchNameAttempts 是撞名后重新抽名字的次数。
const scratchNameAttempts = 16

// newScratchName 生成候选目录名。测试可替换，用来模拟撞名。
var newScratchName = scratchDirName

// AllocDir 在 prefix 下新建一个唯一子目录。默认名不超过 12 个字符。
// 用 Mkdir 原子创建：目标已存在（目录、文件或其他条目）就换一个新名字重试。
func AllocDir(prefix string) (string, error) {
	prefix = filepath.Clean(prefix)
	if prefix == "" || prefix == "." {
		return "", fmt.Errorf("scratch prefix is empty")
	}
	if err := os.MkdirAll(prefix, 0o755); err != nil {
		return "", err
	}
	if st, err := os.Stat(prefix); err != nil {
		return "", err
	} else if !st.IsDir() {
		return "", fmt.Errorf("scratch prefix is not a directory: %s", prefix)
	}
	for i := 0; i < scratchNameAttempts; i++ {
		name, err := newScratchName()
		if err != nil {
			return "", err
		}
		if !validScratchDirName(name) {
			return "", fmt.Errorf("invalid scratch directory name %q", name)
		}
		dir := filepath.Join(prefix, name)
		if err := os.Mkdir(dir, 0o755); err == nil {
			return dir, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("could not allocate a unique scratch directory under %s", prefix)
}

// scratchDirName 生成 tmp-xxxxxxxx，长度固定 12，只含小写字母、数字和连字符。
func scratchDirName() (string, error) {
	suf, err := shortID()
	if err != nil {
		return "", err
	}
	return scratchNamePrefix + suf, nil
}

// validScratchDirName 限制默认目录名：非空、不超过 12、可作为单层目录名。
func validScratchDirName(name string) bool {
	if name == "" || len(name) > scratchNameMax {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}
	return true
}

func shortID() (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// IsolateForTest 把配置文件和临时工作区前缀指到 dir，避免测试写进真实家目录。
func IsolateForTest(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	cfg := filepath.Join(dir, "hermeshd.toml")
	prefix := filepath.Join(dir, "workspace")
	body := "[workspace]\nscratch_prefix = " + fmt.Sprintf("%q", prefix) + "\nunique_dirs = true\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Setenv("HERMESH_CONFIG", cfg); err != nil {
		return err
	}
	Invalidate()
	return nil
}

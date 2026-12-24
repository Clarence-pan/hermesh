// Package skills 按对话上下文发现 SKILL.md，并做短时缓存。
package skills

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"google.golang.org/protobuf/proto"
)

const (
	skillFile = "SKILL.md"
	cacheTTL  = 30 * time.Second
	maxDesc   = 1024
)

// Query 描述一次发现：哪个 agent、哪个项目目录、用户主目录。
type Query struct {
	Agent   string
	Workdir string
	Home    string
	Refresh bool
}

type cacheHit struct {
	at     time.Time
	skills []*sessionv1.SkillEntry
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cacheHit{}
)

// List 返回该上下文可用的 skills。命中未过期缓存时不扫盘。
func List(q Query) []*sessionv1.SkillEntry {
	if q.Home == "" {
		q.Home, _ = os.UserHomeDir()
	}
	key := q.Agent + "\x00" + q.Workdir + "\x00" + q.Home
	if !q.Refresh {
		cacheMu.Lock()
		if hit, ok := cache[key]; ok && time.Since(hit.at) < cacheTTL {
			out := cloneSkills(hit.skills)
			cacheMu.Unlock()
			return out
		}
		cacheMu.Unlock()
	}
	found := discover(q)
	cacheMu.Lock()
	cache[key] = cacheHit{at: time.Now(), skills: cloneSkills(found)}
	cacheMu.Unlock()
	return found
}

// Invalidate 丢掉全部 skills 缓存，供测试或手动刷新。
func Invalidate() {
	cacheMu.Lock()
	cache = map[string]cacheHit{}
	cacheMu.Unlock()
}

// Mention 是发给对应 agent 时双方都能识别的引用写法。
func Mention(agent, name string) string {
	switch agent {
	case "her", "pi", "omp":
		return "/skill:" + name
	case "codex":
		return "$" + name
	default:
		return "/" + name
	}
}

type root struct {
	dir    string
	source string
}

func discover(q Query) []*sessionv1.SkillEntry {
	seenName := map[string]bool{}
	seenPath := map[string]bool{}
	var out []*sessionv1.SkillEntry
	for _, r := range roots(q) {
		for _, skill := range scanRoot(r) {
			if seenPath[skill.Path] || seenName[skill.Name] {
				continue
			}
			if !skill.UserInvocable {
				continue
			}
			seenPath[skill.Path] = true
			seenName[skill.Name] = true
			out = append(out, skill)
		}
	}
	return out
}

func roots(q Query) []root {
	agent := q.Agent
	if agent == "" {
		agent = "acp"
	}
	var out []root
	add := func(dir, source string) {
		if dir == "" {
			return
		}
		out = append(out, root{dir: dir, source: source})
	}
	work := q.Workdir
	home := q.Home

	switch agent {
	case "her":
		addProject(add, work, ".agents", ".her", ".claude")
		if home != "" {
			add(filepath.Join(home, ".her", "skills"), "user")
			add(filepath.Join(home, ".agents", "skills"), "user")
			add(filepath.Join(home, ".claude", "skills"), "user")
			add(filepath.Join(home, ".her", "skills", ".system"), "system")
		}
	case "claude":
		addProject(add, work, ".claude")
		add(filepath.Join(work, "skills"), "project")
		if home != "" {
			add(filepath.Join(home, ".claude", "skills"), "user")
		}
	case "codex":
		addProject(add, work, ".agents", ".codex")
		if home != "" {
			add(filepath.Join(home, ".agents", "skills"), "user")
			add(filepath.Join(home, ".codex", "skills"), "user")
		}
		add("/etc/codex/skills", "extra")
	case "cursor":
		addProject(add, work, ".cursor", ".agents", ".claude", ".codex")
		if home != "" {
			add(filepath.Join(home, ".cursor", "skills"), "user")
			add(filepath.Join(home, ".agents", "skills"), "user")
			add(filepath.Join(home, ".claude", "skills"), "user")
			add(filepath.Join(home, ".codex", "skills"), "user")
		}
	case "opencode":
		addProject(add, work, ".opencode", ".agents", ".claude")
		if home != "" {
			add(filepath.Join(home, ".config", "opencode", "skills"), "user")
			add(filepath.Join(home, ".agents", "skills"), "user")
			add(filepath.Join(home, ".claude", "skills"), "user")
		}
	case "pi":
		addProject(add, work, ".pi", ".agents")
		if home != "" {
			add(filepath.Join(home, ".pi", "agent", "skills"), "user")
			add(filepath.Join(home, ".agents", "skills"), "user")
		}
	case "gemini", "antigravity":
		addProject(add, work, ".agents", ".gemini")
		if home != "" {
			add(filepath.Join(home, ".gemini", "skills"), "user")
			add(filepath.Join(home, ".agents", "skills"), "user")
		}
	case "omp":
		// omp 读项目 .omp/.agents/.claude，以及当前目录的 .codex/.opencode；用户级在 ~/.omp/agent/skills。
		addProject(add, work, ".omp", ".agents", ".claude")
		if work != "" {
			add(filepath.Join(work, ".codex", "skills"), "project")
			add(filepath.Join(work, ".opencode", "skills"), "project")
		}
		if home != "" {
			add(filepath.Join(home, ".omp", "agent", "skills"), "user")
			add(filepath.Join(home, ".agents", "skills"), "user")
		}
	default:
		// 其余 ACP agent：项目与用户的 .agents/skills，并保留仓库里原有的 skills/ 扫描。
		addProject(add, work, ".agents", ".claude")
		if work != "" {
			add(filepath.Join(work, "skills"), "project")
		}
		if home != "" {
			add(filepath.Join(home, ".agents", "skills"), "user")
		}
	}
	return out
}

func addProject(add func(string, string), work string, apps ...string) {
	if work == "" {
		return
	}
	for _, dir := range projectDirs(work) {
		for _, app := range apps {
			add(filepath.Join(dir, app, "skills"), "project")
		}
	}
}

// 从工作目录向上走到含 .git 的仓库根，便于 Codex / Claude 的祖先目录 skills。
func projectDirs(workdir string) []string {
	var dirs []string
	dir := workdir
	for {
		dirs = append(dirs, dir)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return dirs
}

func scanRoot(r root) []*sessionv1.SkillEntry {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil
	}
	var out []*sessionv1.SkillEntry
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") && e.Name() != ".system" {
			continue
		}
		path := filepath.Join(r.dir, e.Name(), skillFile)
		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			continue
		}
		meta := readMeta(path, e.Name())
		out = append(out, &sessionv1.SkillEntry{
			Name:          meta.name,
			Description:   meta.description,
			Path:          path,
			UserInvocable: meta.userInvocable,
			Source:        r.source,
		})
	}
	return out
}

type meta struct {
	name          string
	description   string
	userInvocable bool
}

func readMeta(path, fallback string) meta {
	m := meta{name: fallback, userInvocable: true}
	data, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	text := string(data)
	if !strings.HasPrefix(text, "---") {
		return m
	}
	rest := strings.TrimPrefix(text, "---")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return m
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		key, val, ok := splitYAML(line)
		if !ok {
			continue
		}
		switch key {
		case "name":
			if val != "" {
				m.name = val
			}
		case "description":
			m.description = clip(val, maxDesc)
		case "user-invocable":
			m.userInvocable = val != "false"
		}
	}
	return m
}

func splitYAML(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	i := strings.IndexByte(line, ':')
	if i <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(line[:i])
	val := strings.TrimSpace(line[i+1:])
	val = strings.Trim(val, `"'`)
	return key, val, true
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

func cloneSkills(in []*sessionv1.SkillEntry) []*sessionv1.SkillEntry {
	out := make([]*sessionv1.SkillEntry, len(in))
	for i, s := range in {
		out[i] = proto.Clone(s).(*sessionv1.SkillEntry)
	}
	return out
}

// AgentKey 把 provider 配置收成发现用的 agent 名。
func AgentKey(driver, flavor, instanceID string) string {
	if driver == "her" || instanceID == "her" {
		return "her"
	}
	if driver == "acp" && flavor != "" {
		return flavor
	}
	if driver != "" {
		return driver
	}
	return instanceID
}

// ValidName 判断 skill 名是否可引用。
func ValidName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

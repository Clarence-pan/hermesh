// Package herreflect 只读扫描 Her 的 JSONL 会话日志，供 Harness 反思使用。
package herreflect

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultMaxSessions = 80
	defaultExcerpt     = 4096
	maxLineBytes       = 1 << 20
	maxFileBytes       = 8 << 20
)

// Options 控制一次扫描的时间窗和截断上限。
type Options struct {
	Since           time.Time
	Until           time.Time
	MaxSessions     int
	MaxExcerptBytes int
}

// Session 是一份日志的只读摘录，已脱敏。
type Session struct {
	ID           string
	Path         string
	Title        string
	Cwd          string
	Bot          bool
	StartedAt    time.Time
	UpdatedAt    time.Time
	MessageCount int
	ToolFailures int
	Approvals    int
	Excerpt      string
}

// Result 是一台机器上一次扫描的结果。
type Result struct {
	HerHome      string
	Sessions     []Session
	ScannedFiles int
	Truncated    bool
}

type header struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	CreatedAt string          `json:"created_at"`
	Cwd       string          `json:"cwd"`
	Bot       json.RawMessage `json:"bot"`
	Agent     json.RawMessage `json:"agent"`
}

type entry struct {
	ID      string          `json:"id"`
	TS      string          `json:"ts"`
	Type    string          `json:"type"`
	Message json.RawMessage `json:"message"`
	Title   string          `json:"title"`
}

// Scan 遍历 herHome/sessions 下的 JSONL，按时间过滤并生成脱敏摘录。不改任何文件。
func Scan(herHome string, opt Options) (Result, error) {
	if opt.MaxSessions <= 0 {
		opt.MaxSessions = defaultMaxSessions
	}
	if opt.MaxExcerptBytes <= 0 {
		opt.MaxExcerptBytes = defaultExcerpt
	}
	if opt.Until.IsZero() {
		opt.Until = time.Now().UTC()
	}
	root := filepath.Join(herHome, "sessions")
	out := Result{HerHome: herHome}
	var files []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		// 不跟随指向 sessions 目录之外的符号链接，避免扫到未脱敏的外部文件。
		if !underRoot(root, path) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	sort.Strings(files)
	out.ScannedFiles = len(files)

	var picked []Session
	for _, path := range files {
		sess, ok := readSession(path, herHome, opt)
		if !ok {
			continue
		}
		picked = append(picked, sess)
	}
	// 新的在前，方便反思先看最近摩擦。
	sort.Slice(picked, func(i, j int) bool { return picked[i].UpdatedAt.After(picked[j].UpdatedAt) })
	if len(picked) > opt.MaxSessions {
		picked = picked[:opt.MaxSessions]
		out.Truncated = true
	}
	out.Sessions = picked
	return out, nil
}

func readSession(path, herHome string, opt Options) (Session, bool) {
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		return Session{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return Session{}, false
	}
	defer f.Close()

	limited := io.LimitReader(f, maxFileBytes)
	sc := bufio.NewScanner(limited)
	sc.Buffer(make([]byte, 64*1024), maxLineBytes)

	if !sc.Scan() {
		return Session{}, false
	}
	var h header
	if json.Unmarshal(sc.Bytes(), &h) != nil || h.Type != "session" || h.ID == "" {
		return Session{}, false
	}
	started := parseTime(h.CreatedAt)
	updated := started
	if updated.IsZero() {
		updated = info.ModTime().UTC()
	}

	var (
		title     string
		msgs      int
		fails     int
		approvals int
		lines     []string
	)
	rel, _ := filepath.Rel(herHome, path)
	if rel == "" || strings.HasPrefix(rel, "..") {
		rel = filepath.Base(path)
	}
	lines = append(lines, "session "+h.ID)
	if h.Cwd != "" {
		lines = append(lines, "cwd "+Redact(h.Cwd))
	}

	for sc.Scan() {
		var e entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if ts := parseTime(e.TS); !ts.IsZero() && ts.After(updated) {
			updated = ts
		}
		switch e.Type {
		case "title":
			if e.Title != "" {
				title = e.Title
			}
		case "message":
			msgs++
			role, text, failed, approval := summarizeMessage(e.Message)
			if failed {
				fails++
			}
			if approval {
				approvals++
			}
			if text != "" {
				lines = append(lines, role+": "+text)
			}
		}
	}

	if !inRange(updated, started, info.ModTime().UTC(), opt) {
		return Session{}, false
	}
	excerpt := Redact(strings.Join(lines, "\n"))
	excerpt = clip(excerpt, opt.MaxExcerptBytes)
	if title == "" {
		title = h.ID
	}
	return Session{
		ID:           h.ID,
		Path:         rel,
		Title:        Redact(title),
		Cwd:          Redact(h.Cwd),
		Bot:          len(h.Bot) > 0 && string(h.Bot) != "null",
		StartedAt:    started,
		UpdatedAt:    updated,
		MessageCount: msgs,
		ToolFailures: fails,
		Approvals:    approvals,
		Excerpt:      excerpt,
	}, true
}

func inRange(updated, started, mtime time.Time, opt Options) bool {
	t := updated
	if t.IsZero() {
		t = started
	}
	if t.IsZero() {
		t = mtime
	}
	if !opt.Since.IsZero() && t.Before(opt.Since) {
		return false
	}
	if !opt.Until.IsZero() && t.After(opt.Until.Add(time.Second)) {
		return false
	}
	return true
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func summarizeMessage(raw json.RawMessage) (role, text string, failed, approval bool) {
	if len(raw) == 0 {
		return "message", "", false, false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return "message", clip(string(raw), 240), false, false
	}
	role, _ = m["role"].(string)
	if role == "" {
		role = "message"
	}
	text = flattenContent(m["content"])
	if text == "" {
		if s, ok := m["text"].(string); ok {
			text = s
		}
	}
	low := strings.ToLower(text)
	if strings.Contains(low, "error") || strings.Contains(low, "failed") || m["error"] != nil {
		failed = true
	}
	if strings.Contains(low, "approv") || role == "approval" {
		approval = true
	}
	return role, clip(strings.Join(strings.Fields(text), " "), 280), failed, approval
}

func flattenContent(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, item := range c {
			switch p := item.(type) {
			case string:
				b.WriteString(p)
			case map[string]any:
				if t, ok := p["text"].(string); ok {
					b.WriteString(t)
				} else if t, ok := p["name"].(string); ok {
					b.WriteString(t)
				}
			}
			b.WriteByte(' ')
		}
		return strings.TrimSpace(b.String())
	default:
		return ""
	}
}

func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// CorpusMarkdown 把多环境扫描结果写成反思 agent 可读的只读材料。
// 只写相对标识，不写真实 HER_HOME 或会话文件的绝对路径。
func CorpusMarkdown(envs []EnvScan) string {
	var b strings.Builder
	b.WriteString("# Her session scan corpus\n\n")
	b.WriteString("This folder is a read-only extract. Do not modify any files.\n")
	b.WriteString("Session logs are summarized here; original JSONL files are not available.\n\n")
	for _, env := range envs {
		fmt.Fprintf(&b, "## Environment %s (%s)\n\n", Redact(env.Name), env.MachineID)
		fmt.Fprintf(&b, "- sessions in range: %d\n- files seen: %d\n- truncated: %v\n\n",
			len(env.Result.Sessions), env.Result.ScannedFiles, env.Result.Truncated)
		for _, s := range env.Result.Sessions {
			fmt.Fprintf(&b, "### %s\n\n", Redact(s.Title))
			fmt.Fprintf(&b, "- id: `%s`\n- path: `%s`\n- cwd: `%s`\n- updated: %s\n- messages: %d\n- tool failures: %d\n- approvals: %d\n\n",
				s.ID, Redact(s.Path), Redact(s.Cwd), s.UpdatedAt.Format(time.RFC3339), s.MessageCount, s.ToolFailures, s.Approvals)
			b.WriteString("```\n")
			b.WriteString(Redact(s.Excerpt))
			b.WriteString("\n```\n\n")
		}
	}
	return Redact(b.String())
}

// underRoot 判断 path 解析符号链接后仍落在 root 内。
func underRoot(root, path string) bool {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realRoot, realPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// EnvScan 是一个环境的扫描结果，带显示名。
type EnvScan struct {
	MachineID string
	Name      string
	Result    Result
}

package autoapproval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// Facts 是送给模型的打码后事实。不含 diff，不含用户原文。
type Facts struct {
	Tool          string   `json:"tool"`
	Category      string   `json:"category"`
	Command       string   `json:"command,omitempty"`
	CwdScope      string   `json:"cwd_scope"`
	Paths         []string `json:"paths,omitempty"`
	FileCount     int      `json:"file_count"`
	SecretScan    bool     `json:"secret_scan"`
	SecretRule    string   `json:"secret_rule,omitempty"`
	NetworkHosts  []string `json:"network_hosts,omitempty"`
	Authorization Summary  `json:"authorization"`
	Outside       bool     `json:"outside_workspace"`
	Fidelity      string   `json:"command_fidelity,omitempty"`
	RuntimeMode   string   `json:"runtime_mode,omitempty"`
	Redacted      bool     `json:"-"`
	StateSHA      string   `json:"-"`
}

var secretShape = regexp.MustCompile(`(?i)(-----BEGIN [A-Z ]*PRIVATE KEY-----|Authorization:\s*\S+|api[_-]?key\s*[:=]\s*\S+|tvly-[A-Za-z0-9-]+|sk-[A-Za-z0-9]+|[A-Za-z0-9_]*(KEY|TOKEN|SECRET)\s*[:=]\s*\S+)`)

// ScanSecrets 只看命令、路径和已经在内存里的 diff，返回是否命中以及规则 id。原文不返回。
func ScanSecrets(command, target string, paths []string, diff string) (bool, string) {
	blob := command + "\n" + target + "\n" + strings.Join(paths, "\n") + "\n" + diff
	if secretShape.MatchString(blob) {
		return true, RuleSecretScan
	}
	return false, ""
}

// Redact 把密钥形状换成 [redacted]。拿不准时 ok 为 false，调用方不送该字段。
func Redact(s string) (string, bool) {
	if strings.Contains(s, "\x00") {
		return "", false
	}
	out := secretShape.ReplaceAllString(s, "[redacted]")
	return out, true
}

// BuildFacts 组装模型输入。diff 只用于本机扫描，不进入 JSON。
func BuildFacts(in FactInput) (Facts, error) {
	cmd, ok := Redact(in.Command)
	if !ok {
		return Facts{}, errRedact
	}
	hit, rule := ScanSecrets(in.Command, in.TargetPath, in.Paths, in.Diff)
	if in.SecretScan {
		hit = true
		if rule == "" {
			rule = RuleSecretScan
		}
	}
	paths := make([]string, 0, len(in.Paths)+1)
	add := func(p string) {
		if p == "" {
			return
		}
		rel, outside := relativize(in.Workspace, p)
		if outside {
			rel = "outside:" + path.Base(strings.ReplaceAll(p, "\\", "/"))
		}
		red, good := Redact(rel)
		if !good {
			return
		}
		paths = append(paths, red)
	}
	add(in.TargetPath)
	for _, p := range in.Paths {
		add(p)
	}
	hosts := hostsOf(in.Command, in.NetworkHost)
	f := Facts{
		Tool:          in.ToolName,
		Category:      in.Category,
		Command:       cmd,
		CwdScope:      cwdScope(in.Workspace, in.Cwd),
		Paths:         paths,
		FileCount:     in.FileCount,
		SecretScan:    hit,
		SecretRule:    rule,
		NetworkHosts:  hosts,
		Authorization: in.Summary,
		Outside:       in.OutsideWorkspace,
		Fidelity:      in.Fidelity,
		RuntimeMode:   in.RuntimeMode,
		Redacted:      cmd != in.Command || hit,
	}
	if f.FileCount == 0 {
		f.FileCount = len(paths)
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return Facts{}, err
	}
	sum := sha256.Sum256(raw)
	f.StateSHA = hex.EncodeToString(sum[:])
	return f, nil
}

// StateJSON 是送给 Jev 的 state。再次确认没有 diff 字段。
func (f Facts) StateJSON() string {
	raw, err := json.Marshal(f)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

type FactInput struct {
	Category         string
	ToolName         string
	Command          string
	TargetPath       string
	Paths            []string
	FileCount        int
	Diff             string
	Workspace        string
	Cwd              string
	NetworkHost      string
	OutsideWorkspace bool
	SecretScan       bool
	Fidelity         string
	RuntimeMode      string
	Summary          Summary
}

var errRedact = errString("redaction uncertain")

type errString string

func (e errString) Error() string { return string(e) }

func relativize(workspace, p string) (string, bool) {
	p = strings.ReplaceAll(p, "\\", "/")
	workspace = strings.TrimRight(strings.ReplaceAll(workspace, "\\", "/"), "/")
	if workspace != "" && (p == workspace || strings.HasPrefix(p, workspace+"/")) {
		rel := strings.TrimPrefix(strings.TrimPrefix(p, workspace), "/")
		if rel == "" {
			rel = "."
		}
		return rel, false
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, ":") || strings.HasPrefix(p, "~") {
		return p, true
	}
	return p, false
}

func cwdScope(workspace, cwd string) string {
	if _, outside := relativize(workspace, cwd); outside {
		return "outside"
	}
	return "workspace"
}

var urlHost = regexp.MustCompile(`https?://([^/\s?]+)`)

func hostsOf(command, explicit string) []string {
	var out []string
	add := func(h string) {
		h = strings.TrimSpace(h)
		if i := strings.Index(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		if i := strings.Index(h, ":"); i >= 0 && !strings.Contains(h, "]") {
			// host:port，去掉端口。IPv6 不在这里猜。
			h = h[:i]
		}
		h = strings.Trim(h, "[]")
		if h == "" {
			return
		}
		for _, e := range out {
			if e == h {
				return
			}
		}
		out = append(out, h)
	}
	add(explicit)
	for _, m := range urlHost.FindAllStringSubmatch(command, -1) {
		add(m[1])
	}
	return out
}

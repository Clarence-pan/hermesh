package sandbox

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const regexBudget = 700 // libsandbox STRBUFFSIZE 约 1024，单条 regex 留余量

// GenerateProfile 根据配置生成完整 Seatbelt profile。~ 会展开成当前用户 home。
func GenerateProfile(cfg Config, home string) (string, error) {
	if home == "" {
		var err error
		home, err = userHome()
		if err != nil {
			return "", err
		}
	}
	var b strings.Builder
	b.WriteString("(version 1)\n")
	b.WriteString("(allow default)\n")
	b.WriteString(";; Hermesh agent sandbox: blacklist. Default allow, deny listed paths.\n")
	for i, rule := range normalizeRules(cfg.Rules) {
		lines, err := ruleDenies(rule, home)
		if err != nil {
			return "", fmt.Errorf("rule %d (%s): %w", i+1, rule.Path, err)
		}
		for _, line := range lines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	// 黑名单之后再放行桥接 socket，避免用户把 data dir 整树 deny 后 Agent 连不上 hermeshd。
	for _, line := range BridgeAllowLines(BridgeSocketPaths()...) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, re := range BridgeShortSocketRegexes() {
		if strings.Contains(re, "#") {
			continue
		}
		b.WriteString(fmt.Sprintf("(allow file-read* file-write* (regex #\"%s\"))\n", re))
		b.WriteString(fmt.Sprintf("(allow network-outbound (remote unix-socket (regex #\"%s\")))\n", re))
	}
	return b.String(), nil
}

func ruleDenies(rule Rule, home string) ([]string, error) {
	resolved, err := ResolveRulePath(rule.Path, home)
	if err != nil {
		return nil, err
	}
	ops := denyOps(rule.Deny)
	switch rule.Match {
	case MatchFile:
		return filterDenies(ops, "literal", pathForms(resolved))
	case MatchTree:
		return filterDenies(ops, "subpath", pathForms(resolved))
	case MatchGlob:
		var regexes []string
		for _, form := range globForms(resolved) {
			re, err := globToRegex(form)
			if err != nil {
				return nil, err
			}
			regexes = append(regexes, re)
		}
		return regexDenies(ops, regexes)
	default:
		return nil, fmt.Errorf("unknown match %q", rule.Match)
	}
}

func denyOps(deny string) string {
	if deny == DenyWrite {
		return "file-write*"
	}
	return "file-read* file-write*"
}

func filterDenies(ops, kind string, paths []string) ([]string, error) {
	var filters []string
	for _, p := range paths {
		q, err := sbplQuote(p)
		if err != nil {
			return nil, err
		}
		filters = append(filters, fmt.Sprintf("(%s %s)", kind, q))
	}
	if len(filters) == 0 {
		return nil, fmt.Errorf("no path forms")
	}
	return []string{fmt.Sprintf("(deny %s %s)", ops, strings.Join(filters, " "))}, nil
}

func regexDenies(ops string, regexes []string) ([]string, error) {
	var out []string
	for _, re := range regexes {
		if strings.Contains(re, "#") {
			return nil, fmt.Errorf("regex contains #")
		}
		if len(re) > regexBudget {
			return nil, fmt.Errorf("regex longer than %d bytes", regexBudget)
		}
		out = append(out, fmt.Sprintf("(deny %s (regex #\"%s\"))", ops, re))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no regex forms")
	}
	return out, nil
}

func sbplQuote(s string) (string, error) {
	if !utf8.ValidString(s) {
		return "", fmt.Errorf("path is not valid UTF-8")
	}
	if strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("path contains NUL")
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`, nil
}

// globToRegex 把路径通配符转成 Seatbelt 锚定 regex。
// * 不跨目录，** 跨目录，? 匹配单个非斜杠字符，[abc] 为字符类。
func globToRegex(glob string) (string, error) {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				// ** 跨目录；**/ 让中间目录段可选。
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			class, next, err := readClass(glob, i)
			if err != nil {
				return "", err
			}
			b.WriteString(class)
			i = next
		case '.', '+', '(', ')', '{', '}', '|', '^', '$', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('$')
	return b.String(), nil
}

func readClass(glob string, start int) (string, int, error) {
	// start 指向 '['
	i := start + 1
	if i >= len(glob) {
		return "", 0, fmt.Errorf("unclosed character class")
	}
	var b strings.Builder
	b.WriteByte('[')
	if glob[i] == '!' || glob[i] == '^' {
		b.WriteByte('^')
		i++
	}
	if i < len(glob) && glob[i] == ']' {
		b.WriteByte(']')
		i++
	}
	closed := false
	for i < len(glob) {
		c := glob[i]
		if c == ']' {
			b.WriteByte(']')
			closed = true
			break
		}
		if c == '\\' || c == '"' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
		i++
	}
	if !closed {
		return "", 0, fmt.Errorf("unclosed character class")
	}
	return b.String(), i, nil
}

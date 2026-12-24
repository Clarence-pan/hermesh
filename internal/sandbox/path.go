package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExpandHome 把开头的 ~ 或 ~/ 换成 home。存储层仍保留 ~。
func ExpandHome(p, home string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.ContainsRune(p, 0) {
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
	case p == "~":
		return home, nil
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(home, p[2:]), nil
	case strings.HasPrefix(p, "~"):
		return "", fmt.Errorf("unsupported home form %q", p)
	default:
		return p, nil
	}
}

// ResolveRulePath 展开 ~，要求结果是绝对路径。通配符路径只 Clean 非通配前缀。
func ResolveRulePath(p, home string) (string, error) {
	exp, err := ExpandHome(p, home)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(exp) {
		return "", fmt.Errorf("path must be absolute or start with ~: %s", p)
	}
	if strings.ContainsAny(exp, "*?[") {
		return cleanGlob(exp), nil
	}
	return filepath.Clean(exp), nil
}

func cleanGlob(p string) string {
	i := strings.IndexAny(p, "*?[")
	if i < 0 {
		return filepath.Clean(p)
	}
	prefix, rest := p[:i], p[i:]
	if prefix == "" {
		return p
	}
	// 保留通配段，只整理前面的目录。
	cleaned := filepath.Clean(prefix)
	if strings.HasSuffix(prefix, "/") && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned + rest
}

func hasGlob(p string) bool {
	return strings.ContainsAny(p, "*?[")
}

// pathForms 给出 Seatbelt 需要同时覆盖的路径写法：字面路径、realpath、以及 macOS 的 /var 与 /private/var。
func pathForms(abs string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	add(filepath.Clean(abs))
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		add(resolved)
	}
	add(resolveLikeOS(abs))
	for _, p := range append([]string{}, out...) {
		for _, alias := range darwinAliases(p) {
			add(alias)
		}
	}
	return out
}

// globForms 对通配路径只解析非通配前缀的 symlink / realpath。
func globForms(pattern string) []string {
	i := strings.IndexAny(pattern, "*?[")
	if i < 0 {
		return pathForms(pattern)
	}
	cut := strings.LastIndex(pattern[:i], "/")
	dir := "/"
	suffix := pattern
	if cut > 0 {
		dir = pattern[:cut]
		suffix = pattern[cut:]
	} else if cut == 0 {
		dir = "/"
		suffix = pattern
	}
	seen := map[string]bool{}
	var out []string
	for _, form := range pathForms(dir) {
		joined := strings.TrimRight(form, "/") + suffix
		if form == "/" {
			if strings.HasPrefix(suffix, "/") {
				joined = suffix
			} else {
				joined = "/" + suffix
			}
		}
		if !seen[joined] {
			seen[joined] = true
			out = append(out, joined)
		}
	}
	return out
}

func darwinAliases(p string) []string {
	var out []string
	switch {
	case p == "/tmp" || strings.HasPrefix(p, "/tmp/"):
		out = append(out, "/private"+p)
	case p == "/var" || strings.HasPrefix(p, "/var/"):
		out = append(out, "/private"+p)
	case p == "/private/tmp" || strings.HasPrefix(p, "/private/tmp/"):
		out = append(out, strings.TrimPrefix(p, "/private"))
	case p == "/private/var" || strings.HasPrefix(p, "/private/var/"):
		out = append(out, strings.TrimPrefix(p, "/private"))
	}
	return out
}

// resolveLikeOS 按内核顺序解析已存在的 symlink，尚未存在的分量保持字面。
func resolveLikeOS(absPath string) string {
	vol := filepath.VolumeName(absPath)
	parts := strings.FieldsFunc(absPath[len(vol):], func(r rune) bool { return r == '/' || r == filepath.Separator })
	dest := vol + string(filepath.Separator)
	for _, part := range parts {
		switch part {
		case ".":
			continue
		case "..":
			dest = filepath.Dir(dest)
		default:
			dest = filepath.Join(dest, part)
			if resolved, err := filepath.EvalSymlinks(dest); err == nil {
				dest = resolved
			}
		}
	}
	return dest
}

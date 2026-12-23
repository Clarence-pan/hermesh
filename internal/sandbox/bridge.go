package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hermeshai/hermesh/internal/paths"
)

// BridgeSocketPaths 是沙箱内进程需要连上的 hermeshd socket（会话工具 + 沙箱外执行）。
func BridgeSocketPaths() []string {
	dir := paths.DataDir()
	if dir == "" {
		return nil
	}
	return []string{
		filepath.Join(dir, "tools.sock"),
		filepath.Join(dir, "unsandboxed.sock"),
		filepath.Join(dir, "run", "tools.pipe"),
		filepath.Join(dir, "run", "unsandboxed.pipe"),
	}
}

// BridgeShortSocketRegexes 覆盖 data dir 过长时落到短临时目录的 socket 名。
func BridgeShortSocketRegexes() []string {
	tmp := os.TempDir()
	if len(tmp) > 40 {
		tmp = "/tmp"
	}
	esc := escapeSeatbeltRegex(tmp)
	return []string{
		"^" + esc + `/hermesh-[A-Za-z0-9_]{1,12}\.sock$`,
		"^" + esc + `/hermesh-u-[A-Za-z0-9_]{1,12}\.sock$`,
	}
}

// BridgeAllowLines 在 deny 规则之后显式放行桥接 socket，且不削弱用户黑名单对其它路径的限制。
func BridgeAllowLines(sockPaths ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range sockPaths {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		q, err := sbplQuote(p)
		if err != nil {
			continue
		}
		// Unix socket 的 connect 走 file-read/write 与 network-outbound。
		out = append(out, fmt.Sprintf("(allow file-read* file-write* (literal %s))", q))
		out = append(out, fmt.Sprintf("(allow network-outbound (remote unix-socket (path-literal %s)))", q))
		if dir := filepath.Dir(p); dir != "" && dir != "." && dir != string(os.PathSeparator) {
			if dq, err := sbplQuote(dir); err == nil && !seen["dir:"+dir] {
				seen["dir:"+dir] = true
				out = append(out, fmt.Sprintf("(allow file-read* (literal %s))", dq))
			}
		}
	}
	return out
}

func escapeSeatbeltRegex(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch c {
		case '.', '+', '(', ')', '{', '}', '|', '^', '$', '\\', '[', ']', '*', '?':
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

package diskmon

import "strings"

// NormalizeVolumeRoot 把 Windows 卷路径收成带尾反斜杠的形式，盘符统一大写，便于按盘去重。
// 可在非 Windows 上跑单元测试。
func NormalizeVolumeRoot(root string) string {
	root = strings.TrimSpace(strings.ReplaceAll(root, "/", `\`))
	if root == "" {
		return root
	}
	if len(root) >= 2 && root[1] == ':' {
		c := root[0]
		if c >= 'a' && c <= 'z' {
			root = string(c-32) + root[1:]
		}
	}
	if !strings.HasSuffix(root, `\`) {
		root += `\`
	}
	return root
}

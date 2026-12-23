//go:build darwin

package sandbox

import "os"

// Supported 表示这台 Mac 能跑系统自带的 sandbox-exec。
func Supported() bool {
	st, err := os.Stat(sandboxExec)
	return err == nil && !st.IsDir()
}

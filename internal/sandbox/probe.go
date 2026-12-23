package sandbox

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	probeEnv     = "HERMESH_SANDBOX_PROBE"
	probeOpEnv   = "HERMESH_SANDBOX_PROBE_OP"
	probePathEnv = "HERMESH_SANDBOX_PROBE_PATH"

	ProbeOK     = 0
	ProbeError  = 1
	ProbeDenied = 2
)

// IsProbe 表示当前进程是 sandbox-exec 拉起的探测子进程。
func IsProbe() bool {
	return os.Getenv(probeEnv) == "1"
}

// ProbeMain 在沙箱内做一次读或写探测，然后以退出码结束。
func ProbeMain() int {
	return RunProbe(os.Getenv(probeOpEnv), os.Getenv(probePathEnv))
}

// RunProbe 对 path 做真实的 open/readdir/write 探测。
// 读：打开并读 1 字节；目录则列出一项。
// 写：已有文件只以写方式打开、不改内容；目录里建临时文件再删掉；
// 不存在的路径用 O_EXCL 创建后立刻删除。拒绝时返回 ProbeDenied。
func RunProbe(op, path string) int {
	path = strings.TrimSpace(path)
	if path == "" {
		fmt.Fprintln(os.Stderr, "sandbox probe: empty path")
		return ProbeError
	}
	switch op {
	case "read":
		return probeRead(path)
	case "write":
		return probeWrite(path)
	default:
		fmt.Fprintf(os.Stderr, "sandbox probe: unknown op %q\n", op)
		return ProbeError
	}
}

func probeRead(path string) int {
	st, err := os.Stat(path)
	if err != nil {
		return probeErr(err)
	}
	if st.IsDir() {
		f, err := os.Open(path)
		if err != nil {
			return probeErr(err)
		}
		defer f.Close()
		_, err = f.Readdirnames(1)
		if err != nil && !errors.Is(err, io.EOF) {
			return probeErr(err)
		}
		return ProbeOK
	}
	f, err := os.Open(path)
	if err != nil {
		return probeErr(err)
	}
	defer f.Close()
	buf := make([]byte, 1)
	_, err = f.Read(buf)
	if err != nil && !errors.Is(err, io.EOF) {
		return probeErr(err)
	}
	return ProbeOK
}

func probeWrite(path string) int {
	st, err := os.Stat(path)
	if err == nil && st.IsDir() {
		f, err := os.CreateTemp(path, ".hermesh-sandbox-probe-*")
		if err != nil {
			return probeErr(err)
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return ProbeOK
	}
	if err == nil {
		// 已有文件：只申请写打开，不截断、不写入。
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return probeErr(err)
		}
		_ = f.Close()
		return ProbeOK
	}
	if !os.IsNotExist(err) {
		return probeErr(err)
	}
	// 目标还不存在：在父目录可写的前提下创建后立刻删掉。
	if dir := filepath.Dir(path); dir != "" {
		if _, dirErr := os.Stat(dir); dirErr != nil {
			return probeErr(dirErr)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return probeErr(err)
	}
	_ = f.Close()
	_ = os.Remove(path)
	return ProbeOK
}

func probeErr(err error) int {
	if err == nil {
		return ProbeOK
	}
	fmt.Fprintln(os.Stderr, err.Error())
	if isDenied(err) {
		return ProbeDenied
	}
	return ProbeError
}

func isDenied(err error) bool {
	if os.IsPermission(err) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == syscall.EPERM || errno == syscall.EACCES
	}
	return false
}

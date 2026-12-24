package herhost

import (
	"context"
	"io"
	"os"
	"os/exec"

	rt "github.com/hermeshai/hermesh/internal/runtime"
)

// StartReflectExec 拉起只读的 her exec：只给 read 工具，手动审批，工作目录是扫描语料。
func StartReflectExec(ctx context.Context, bin, dir, herHome, resume, prompt string) (*exec.Cmd, io.ReadCloser, error) {
	args := []string{"exec", "--output", "stream-json", "--tools", "read", "--permission-mode", "manual", "--cwd", dir}
	if resume != "" {
		args = append(args, "--resume", resume)
	}
	args = append(args, prompt)
	cmd := rt.Command(ctx, bin, args...)
	cmd.Dir = dir
	env := os.Environ()
	env = append(env, "HER_PERMISSION_MODE=manual")
	if herHome != "" {
		env = append(env, "HER_HOME="+herHome)
	}
	cmd.Env = env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return cmd, stdout, nil
}

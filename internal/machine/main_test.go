package machine

import (
	"os"
	"testing"

	"github.com/hermeshai/hermesh/internal/workspace"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hermesh-machine-workspace")
	if err != nil {
		panic(err)
	}
	if err := workspace.IsolateForTest(dir); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

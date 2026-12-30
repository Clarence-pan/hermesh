//go:build unix

package runtime

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A process an earlier hermeshd recorded and left running is ended, with the command it runs; one
// that only has the pid of such a process is left alone.
func TestKillRecorded(t *testing.T) {
	dir := t.TempDir()
	leave := func(started string) (agent, command int) {
		t.Helper()
		c := exec.Command("/bin/sh", "-c", `sleep 60 & echo $!; wait`)
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		out, _ := c.StdoutPipe()
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		go c.Wait()
		agent = c.Process.Pid
		t.Cleanup(func() { syscall.Kill(-agent, syscall.SIGKILL) })
		var line [32]byte
		n, _ := out.Read(line[:])
		command, _ = strconv.Atoi(strings.TrimSpace(string(line[:n])))
		if procID(agent) == "" {
			t.Skip("this system does not tell when a process started")
		}
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(agent)), []byte(cmp.Or(started, procID(agent))), 0o600); err != nil {
			t.Fatal(err)
		}
		return agent, command
	}
	agent, command := leave("")
	other, _ := leave("1 at another time")
	KillRecorded(dir)
	for deadline := time.Now().Add(5 * time.Second); alive(agent) || alive(command); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("left running: the agent %v, its command %v", alive(agent), alive(command))
		}
	}
	if !alive(other) {
		t.Error("ended a process that is not the one recorded")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("%d records left", len(left))
	}
}

func TestRecord(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agents")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	out, _, err := RunCommand(WithProcDir(ctx, dir), "/bin/sh", []string{"-c", `echo $$; until [ -e "$0/$$" ]; do sleep 0.01; done; ls "$0"`, dir}, "", nil)
	if pid, noted, _ := strings.Cut(strings.TrimSpace(string(out)), "\n"); err != nil || pid != noted {
		t.Fatalf("the command %q ran with the records %q: %v", pid, noted, err)
	}
	p := startSh(t, "read line")
	p.Record(dir)
	if records, _ := os.ReadDir(dir); len(records) != 1 || records[0].Name() != strconv.Itoa(p.Pgid()) {
		t.Fatalf("records while it runs: %v", records)
	}
	p.Stop(time.Second)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		records, _ := os.ReadDir(dir)
		if len(records) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("records after it ended: %v", records)
		}
	}
}

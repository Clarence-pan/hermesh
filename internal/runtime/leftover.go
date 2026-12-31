package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Record notes in dir, while p runs, that it does. A hermeshd that is killed leaves its agents
// running: they go on for a while with nobody to ask or to stop them, in the folder where the next
// hermeshd goes on with their turns. That one finds them here (KillRecorded).
func (p *Proc) Record(dir string) {
	note := record(dir, p.pid)
	go func() {
		<-p.done
		os.Remove(note)
	}()
}

type procDirKey struct{}

// WithProcDir has the commands that RunCommand runs with ctx noted in dir, as Record does.
func WithProcDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, procDirKey{}, dir)
}

// recordCommand notes a command RunCommand runs, if ctx says where. It returns the note, for
// RunCommand to remove.
func recordCommand(ctx context.Context, pid int) string {
	dir, _ := ctx.Value(procDirKey{}).(string)
	return record(dir, pid)
}

func record(dir string, pid int) (note string) {
	if dir == "" {
		return ""
	}
	id := procID(pid)
	if id == "" {
		return ""
	}
	note = filepath.Join(dir, strconv.Itoa(pid))
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(note, []byte(id), 0o600)
	return note
}

// KillRecorded ends the processes an earlier hermeshd noted in dir and left running, with all they
// started, and returns once they are gone.
func KillRecorded(dir string) {
	records, _ := os.ReadDir(dir)
	var wg sync.WaitGroup
	for _, r := range records {
		wg.Go(func() {
			file := filepath.Join(dir, r.Name())
			b, _ := os.ReadFile(file)
			pid, _ := strconv.Atoi(r.Name())
			if id := procID(pid); id != "" && id == string(b) {
				KillTree(pid)
			}
			os.Remove(file)
		})
	}
	wg.Wait()
}

// procID tells a running process from a later one with its pid by when it started, which Linux
// counts from the boot; "" when that is not known.
func procID(pid int) string {
	start, ok := procStartOf(pid)
	if !ok {
		return ""
	}
	boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strconv.FormatInt(start, 10) + " " + strings.TrimSpace(string(boot))
}

package owner

import (
	"bytes"
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel"
	kstore "github.com/hermeshai/hermesh/internal/kernel/store"
)

// Files of every size come whole through the relay, read as the apps read
// them (no length asked for), what is past the head over the second tunnel;
// also when that one cannot be had.
func TestLargeFilesTakeTheirOwnTunnel(t *testing.T) {
	l := newShareLab(t)
	an := l.newOwner("An")
	m, _, _ := an.newMachine()
	repo := t.TempDir()
	sid := "s_" + kernel.SessionPrefix(m.MachineID()) + "_01jbulk00000000000000001"
	if err := m.Sessions().SyncWorkspace("demo", repo, "main", identityv1.Workspace_WORKSPACE_IN_PLACE, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sessions().Store().Mutate(func(tx *kstore.Tx) error {
		return tx.PutSession(&sessionv1.Session{SessionId: sid, MachineId: m.MachineID(), ProjectId: "demo", CreatedBy: an.ownerID,
			Status: sessionv1.SessionStatus_SESSION_STATUS_IDLE})
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	o := an.newDevice().d.owner()
	var err error
	l.eventually("the relay", func() bool { _, err = o.relay(ctx); return err == nil })
	c := o.liveClient()
	c.ForgetDirect()
	pm, err := c.RelayMachine(ctx, m.MachineID())
	if err != nil {
		t.Fatal(err)
	}
	if !pm.HasBulk() {
		t.Fatalf("no second tunnel over %q", pm.Path())
	}

	read := func(t *testing.T, path string, length uint32) (data []byte, calls int) {
		t.Helper()
		for size := uint64(1); uint64(len(data)) < size; {
			calls++
			r, err := readFileBytes(ctx, pm, &sessionv1.ReadFileBytesRequest{SessionId: sid, Path: path, Offset: uint64(len(data)), Length: length})
			if err != nil {
				t.Fatalf("%s from %d: %v", path, len(data), err)
			}
			if size = r.Size; len(r.Data) == 0 {
				break
			}
			data = append(data, r.Data...)
		}
		return data, calls
	}
	rnd := rand.New(rand.NewSource(1))
	for _, f := range []struct {
		name  string
		size  int
		calls int
	}{{"empty", 0, 1}, {"small", 10_000, 1}, {"head", fileHead, 1}, {"head1", fileHead + 1, 1}, {"photo", 3 << 20, 1}, {"part", 4 << 20, 1}, {"film", 9 << 20, 3}} {
		want := make([]byte, f.size)
		rnd.Read(want)
		if err := os.WriteFile(filepath.Join(repo, f.name), want, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, calls := read(t, f.name, 0); !bytes.Equal(got, want) || calls != f.calls {
			t.Fatalf("%s: %d of %d bytes, the same: %v, in %d calls, want %d", f.name, len(got), len(want), bytes.Equal(got, want), calls, f.calls)
		}
		if got, _ := read(t, f.name, 1<<20); !bytes.Equal(got, want) {
			t.Fatalf("%s by the MiB: %d of %d bytes, or others", f.name, len(got), len(want))
		}
	}

	bulk := pm.Bulk(ctx)
	if bulk == nil || bulk == pm {
		t.Fatal("no second tunnel")
	}
	before := bulk.Heard()
	read(t, "small", 0)
	read(t, "photo", 0)
	if !bulk.Heard().After(before) {
		t.Fatal("a large file did not take the second tunnel")
	}
	bulk.Close() // lost by itself: the next one asks for another
	want, _ := os.ReadFile(filepath.Join(repo, "film"))
	if got, _ := read(t, "film", 0); !bytes.Equal(got, want) {
		t.Fatal("a file read after the second tunnel was lost is not whole")
	}
	if again := pm.Bulk(ctx); again == nil || again == bulk || !again.Alive() {
		t.Fatal("the lost second tunnel was not replaced")
	}
}

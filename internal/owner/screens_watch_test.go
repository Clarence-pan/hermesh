package owner

import (
	"testing"

	localv1 "github.com/hermeshai/hermesh/gen/go/hermesh/local/v1"
	machinev1 "github.com/hermeshai/hermesh/gen/go/hermesh/machine/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
)

func TestDrainSessionChangesFastPathAndBurstCoalesce(t *testing.T) {
	ch := make(chan *localv1.WatchSessionsResponse, 8)
	first := &localv1.WatchSessionsResponse{
		Sessions: []*sessionv1.Session{{SessionId: "s1", Title: "v1"}},
	}
	got, ok := drainSessionChanges(first, ch)
	if !ok || got != first {
		t.Fatalf("expected zero-copy fast path when channel is empty, got ok=%v same=%v", ok, got == first)
	}

	// Queue multiple updates: s1 updated twice, s2 updated then deleted, s3 deleted then recreated.
	ch <- &localv1.WatchSessionsResponse{
		Sessions: []*sessionv1.Session{
			{SessionId: "s2", Title: "temp"},
			{SessionId: "s1", Title: "v2"},
		},
		DeletedSessionIds: []string{"s3"},
	}
	ch <- &localv1.WatchSessionsResponse{
		MachinesChanged: true,
		Sessions: []*sessionv1.Session{
			{SessionId: "s1", Title: "v3"},
			{SessionId: "s3", Title: "reborn"},
		},
		DeletedSessionIds: []string{"s2"},
	}

	merged, ok := drainSessionChanges(first, ch)
	if !ok {
		t.Fatal("expected open channel")
	}
	if !merged.MachinesChanged {
		t.Fatal("expected MachinesChanged to propagate")
	}
	if len(merged.Sessions) != 2 || merged.Sessions[0].SessionId != "s1" || merged.Sessions[0].Title != "v3" ||
		merged.Sessions[1].SessionId != "s3" || merged.Sessions[1].Title != "reborn" {
		t.Fatalf("unexpected merged sessions: %+v", merged.Sessions)
	}
	if len(merged.DeletedSessionIds) != 1 || merged.DeletedSessionIds[0] != "s2" {
		t.Fatalf("unexpected deleted ids: %+v", merged.DeletedSessionIds)
	}
}

func TestWatchResponseEmpty(t *testing.T) {
	if !watchResponseEmpty(nil) || !watchResponseEmpty(&localv1.WatchResponse{}) {
		t.Fatal("expected empty WatchResponse to be detected")
	}
	if watchResponseEmpty(&localv1.WatchResponse{WorkVersion: 1}) {
		t.Fatal("expected WorkVersion=1 to be non-empty")
	}
	if watchResponseEmpty(&localv1.WatchResponse{HerKeptVersion: 2}) {
		t.Fatal("expected HerKeptVersion=2 to be non-empty")
	}
	if watchResponseEmpty(&localv1.WatchResponse{Sessions: []*sessionv1.Session{{SessionId: "s1"}}}) {
		t.Fatal("expected Sessions to be non-empty")
	}
}

// A machine's free disk space that moved a little is not news to a screen.
func TestKeepDiskFree(t *testing.T) {
	const mb = 1 << 20
	with := func(free uint64) *localv1.Machine {
		return &localv1.Machine{Status: &machinev1.MachineStatus{DiskFreeBytes: free}}
	}
	for _, c := range []struct{ was, now, want uint64 }{
		{400000 * mb, 397000 * mb, 400000 * mb}, // under 1 %
		{400000 * mb, 396000 * mb, 396000 * mb},
		{1000 * mb, 1063 * mb, 1000 * mb}, // under 64 MB
		{1000 * mb, 936 * mb, 936 * mb},
		{0, 1000 * mb, 1000 * mb}, // not known before
		{1000 * mb, 0, 0},         // not known now
	} {
		m := with(c.now)
		replicas := m.Status
		keepDiskFree(with(c.was), m)
		if got := m.Status.DiskFreeBytes; got != c.want {
			t.Errorf("from %d to %d MB: %d MB, want %d", c.was/mb, c.now/mb, got/mb, c.want/mb)
		}
		if replicas.DiskFreeBytes != c.now {
			t.Errorf("from %d to %d MB: the replica's own status was written to", c.was/mb, c.now/mb)
		}
	}
	keepDiskFree(nil, &localv1.Machine{}) // new here, and its state not known yet
}

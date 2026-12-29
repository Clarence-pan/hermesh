package kernel

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/runtime"
)

// texts folds a session's events as the apps do: a delta extends an item
// they hold, an item replaces it.
type texts struct {
	mu   sync.Mutex
	text map[string]string
}

func (f *texts) apply(ev *sessionv1.SessionEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ev.Item != nil {
		f.text[ev.Item.ItemId] = ev.Item.Text
	} else if had, ok := f.text[ev.TargetItemId]; ok {
		f.text[ev.TargetItemId] = had + ev.TextDelta
	}
	return nil
}

func (f *texts) holds(want string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.text {
		if s == want {
			return true
		}
	}
	return false
}

func (f *texts) await(t *testing.T, want string) {
	t.Helper()
	for deadline := time.Now().Add(8 * time.Second); !f.holds(want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.mu.Lock()
			defer f.mu.Unlock()
			t.Fatalf("no item reads as the %d characters typed out; have %d items: %.200v", len(want), len(f.text), f.text)
		}
	}
}

// Deltas are not stored. Who subscribes again in the middle of a reply (its
// connection was lost), or reads slower than the reply is typed out, still
// ends up with all of it, before the reply ends and is sent whole.
func TestResumedAndSlowSubscribersHaveTheTextSoFar(t *testing.T) {
	for _, kind := range []runtime.EventKind{runtime.EventAssistantDelta, runtime.EventReasoningDelta} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pieces, end := make(chan string), make(chan struct{})
			drv := &customTestDriver{
				kind: "custom",
				caps: &sessionv1.ProviderCapabilities{NativeResume: true},
				onStart: func(context.Context, runtime.StartSpec) (runtime.Session, error) {
					return &customTestSession{events: make(chan runtime.Event, 32), onTurn: func(_ context.Context, _ runtime.TurnInput, ch chan<- runtime.Event) {
						for p := range pieces {
							ch <- runtime.Event{Kind: kind, ItemID: "i1", Text: p}
						}
						<-end
						ch <- runtime.Event{Kind: runtime.EventTurnCompleted}
					}}, nil
				},
			}
			eng, err := Open(Config{DataDir: t.TempDir(), MachineID: "m_resume", Drivers: map[string]runtime.Driver{"custom": drv}, IdleTTL: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			defer eng.Close()
			owner := OwnerPrincipal("dev_owner", "Owner")
			if _, err := eng.UpsertProviderInstance(ctx, owner, &sessionv1.ProviderInstanceConfig{InstanceId: "custom-agent", Driver: "custom", DisplayName: "Custom", Enabled: true}); err != nil {
				t.Fatal(err)
			}
			l, err := eng.StartSession(ctx, owner, &sessionv1.StartSessionRequest{
				ModelSelection: &sessionv1.ModelSelection{InstanceId: "custom-agent", Model: "m1"}, InitialPrompt: "go",
			})
			if err != nil {
				t.Fatal(err)
			}
			sid := l.Session.SessionId
			var want strings.Builder
			typeOut := func(n int) {
				for range n {
					p := fmt.Sprintf("%d ", want.Len())
					want.WriteString(p)
					pieces <- p
				}
			}

			// One subscriber reads all along, one stops reading at a piece.
			live, slow := &texts{text: map[string]string{}}, &texts{text: map[string]string{}}
			go eng.SubscribeSession(ctx, owner, sid, 0, live.apply)
			release := make(chan struct{})
			go eng.SubscribeSession(ctx, owner, sid, 0, func(ev *sessionv1.SessionEvent) error {
				if ev.TextDelta != "" {
					<-release
				}
				return slow.apply(ev)
			})
			typeOut(20)
			live.await(t, want.String())

			// What a device had when it was cut off; the reply goes on.
			resumed := &texts{text: map[string]string{}}
			live.mu.Lock()
			for id, s := range live.text {
				resumed.text[id] = s
			}
			live.mu.Unlock()
			cur, err := eng.st.Session(sid)
			if err != nil {
				t.Fatal(err)
			}
			for range 5 {
				typeOut(200) // more than a subscriber's buffer holds, all in all
				live.await(t, want.String())
			}
			go eng.SubscribeSession(ctx, owner, sid, cur.GetProgress().GetLastEventSeq(), resumed.apply)
			resumed.await(t, want.String())
			close(release)
			slow.await(t, want.String())

			typeOut(20)
			for _, f := range []*texts{live, resumed, slow} {
				f.await(t, want.String())
			}
			close(pieces)
			close(end)
			waitForSessionStatus(t, eng, owner, sid, sessionv1.SessionStatus_SESSION_STATUS_IDLE)
			eng.mu.Lock()
			defer eng.mu.Unlock()
			if len(eng.live) != 0 {
				t.Fatalf("the ended reply is still kept: %d sessions", len(eng.live))
			}
		})
	}
}

package kernel

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel/store"
	"google.golang.org/protobuf/proto"
)

// restartedCode is the notice in a turn that goes on after hermeshd started again.
const restartedCode = "hermesh_restarted"

const restartNote = "[Hermesh] Hermesh restarted and cut off your last turn; the commands, background tasks and sub-agents it had running were stopped. Check what is already done, then continue from where you stopped. Do not start over."

// Stopping says that hermeshd is about to end, as soon as that is known: its agents end too, by
// themselves when the whole computer shuts down, and none of their turns ends with that. They go on
// once hermeshd is back.
func (e *Engine) Stopping() { e.bgCancel() }

// stoppingToo: an agent ended in the middle of its turn because hermeshd is about to end as well. A
// computer that shuts down ends both at once, and hermeshd may hear of its own end last.
func (e *Engine) stoppingToo() bool {
	select {
	case <-e.bgCtx.Done():
		return true
	case <-time.After(time.Second):
		return false
	}
}

// ResumeInterrupted goes on with the turns hermeshd's last end cut off (recoverOrphans kept them),
// each in the same run and in its agent's own conversation. Open does not do it by itself: it also
// opens the sessions for hermeshd's commands, and before agents have what they use of hermeshd.
func (e *Engine) ResumeInterrupted() {
	e.mu.Lock()
	cut := e.cutOff
	e.cutOff = nil
	e.mu.Unlock()
	for _, r := range cut {
		stopped := false
		events, err := e.st.Mutate(func(tx *store.Tx) error {
			now, err := tx.GetRun(r.RunId)
			if stopped = now.GetInterruptedBy() != nil; err != nil || stopped {
				return err
			}
			if now.Status != sessionv1.RunStatus_RUN_STATUS_RUNNING {
				return errors.New("the turn has ended since")
			}
			it := &sessionv1.TurnItem{
				ItemId:    newID("ntc"),
				SessionId: r.SessionId,
				RunId:     r.RunId,
				Kind:      sessionv1.TurnItemKind_TURN_ITEM_KIND_SYSTEM_NOTICE,
				Status:    "completed",
				Text:      "Continued after Hermesh restarted.",
				Code:      restartedCode,
			}
			if err := tx.PutTurnItem(it); err != nil {
				return err
			}
			return tx.AppendEvent(&sessionv1.SessionEvent{SessionId: r.SessionId, Type: "item.updated", Item: it})
		})
		if stopped {
			e.finishRunInterrupted(r.SessionId, r.RunId, "interrupted", nil, nil)
		}
		if err != nil || stopped {
			continue
		}
		e.log.Info("a turn goes on after the restart", "session", r.SessionId, "run", r.RunId)
		e.publish(events, nil)
		e.spawnRun(r.SessionId, r.RunId, r.Intent == sessionv1.DispatchIntent_DISPATCH_INTENT_FRESH_CONTEXT)
		// Someone stopped it before there was anything to stop.
		if now, err := e.st.Run(r.RunId); err == nil && now.InterruptedBy != nil {
			e.mu.Lock()
			if cancel := e.runCancels[r.RunId]; cancel != nil {
				cancel()
			}
			e.mu.Unlock()
		}
	}
}

// StopAll stops what every session is doing, for the owner who is about to stop hermeshd: none of it
// goes on by itself once hermeshd is back. What can be answered then stays open, and what is queued
// waits for the owner.
func (e *Engine) StopAll(ctx context.Context, p *Principal) error {
	sessions, err := e.st.QuerySessions(store.SessionFilter{IncludeSide: true})
	if err != nil {
		return err
	}
	// An agent that does not stop is ended after 2 seconds; the stop holds without it (noteStopTx).
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range sessions {
		if reqs, _ := e.st.RuntimeRequests(s.SessionId); s.ActiveRunId == "" || slices.ContainsFunc(reqs, staysOpen) {
			continue
		}
		wg.Go(func() {
			if _, err := e.InterruptSession(ctx, p, &sessionv1.InterruptSessionRequest{SessionId: s.SessionId, HoldQueue: s.QueuedRunCount > 0}); err != nil {
				e.log.Warn("stopping a session before hermeshd", "session", s.SessionId, "err", err)
				return
			}
			for ctx.Err() == nil {
				if r, err := e.st.Run(s.ActiveRunId); err != nil || r.CompletedAt != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
	wg.Wait()
	return nil
}

// staysOpen: what an agent asked can still be answered once hermeshd is back, in a turn of its own.
func staysOpen(rq *sessionv1.RuntimeRequest) bool {
	return rq.Status == sessionv1.RuntimeRequestStatus_RUNTIME_REQUEST_STATUS_PENDING &&
		(rq.Kind == sessionv1.RuntimeRequestKind_RUNTIME_REQUEST_KIND_USER_INPUT || rq.Kind == sessionv1.RuntimeRequestKind_RUNTIME_REQUEST_KIND_PLAN_REVIEW)
}

// noteStopTx writes down that someone stops the running turn, before its agent is told: the agent may
// take a while to end, and hermeshd may end first. The turn does not go on then (ResumeInterrupted).
func noteStopTx(tx *store.Tx, runID string, by *sessionv1.Actor) error {
	r, err := tx.GetRun(runID)
	if err != nil {
		return err
	}
	r.InterruptedBy = proto.Clone(by).(*sessionv1.Actor)
	return tx.PutRun(r)
}

// goesOn: r, cut off by hermeshd's end, goes on once it is back (ResumeInterrupted). What does not
// is left to the owner, as a crash.
func goesOn(tx *store.Tx, sess *sessionv1.Session, r *sessionv1.Run) bool {
	if r.RunId != sess.ActiveRunId || sess.Status == sessionv1.SessionStatus_SESSION_STATUS_ARCHIVED ||
		(r.Status != sessionv1.RunStatus_RUN_STATUS_RUNNING && r.Status != sessionv1.RunStatus_RUN_STATUS_WAITING_REQUEST) {
		return false
	}
	// The owner's own command, cut off: only the owner knows whether it may run a second time.
	if _, isShell := shellShortcut(sess, r.GetAuthor(), r.Prompt); isShell && r.ProviderSessionId == "" {
		return false
	}
	// A turn hermeshd ends in time and again may be what ends it.
	items, _ := tx.RunTurnItems(sess.SessionId, r.RunId)
	times := 0
	for _, it := range items {
		if it.Code == restartedCode && time.Since(it.GetCreatedAt().AsTime()) < time.Hour {
			times++
		}
	}
	return times < 3
}

// restartPrompt is what an agent is told that goes on with run after a restart: that it was cut
// off, and all it was asked in the turn, prompt first. It may have lost that: a power cut takes
// what it had not written to the disk yet.
func (e *Engine) restartPrompt(run *sessionv1.Run, prompt string, atts []*sessionv1.AttachmentRef) (string, []*sessionv1.AttachmentRef) {
	var asked []string
	if prompt != "" {
		asked = append(asked, prompt)
	}
	items, _ := e.st.TurnItems(run.SessionId)
	for _, it := range items {
		switch {
		case it.RunId != run.RunId:
			continue
		case it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_USER_MESSAGE && (it.Status == "steered" || it.Status == "promoted_to_steer"):
			asked = append(asked, agentPrompt(it.Text, it.Quotes))
		case it.Kind == sessionv1.TurnItemKind_TURN_ITEM_KIND_MESSAGE_RECEIVED && it.MailDelivered == "joined":
			asked = append(asked, fmt.Sprintf("[Message from %s (%s)]\n%s", it.MailName, it.MailAddress, it.Text))
		default:
			continue
		}
		atts = append(atts, it.Attachments...)
	}
	if len(asked) == 0 {
		return restartNote, atts
	}
	return restartNote + " The message you were working on, in case you no longer have it:\n\n" + strings.Join(asked, "\n\n"), atts
}

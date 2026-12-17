package herhost

import (
	"context"
	"encoding/json"
	"time"
)

// RoutineNote is one step of a scheduled task, for the daemon to mirror as a session.
// Phase is started, event, or ended.
type RoutineNote struct {
	Phase      string
	RunID      string
	RoutineID  string
	Name       string
	HerSession string
	Outcome    string
	Summary    string
	BotID      string
	Event      json.RawMessage
	Transcript json.RawMessage
}

// liveRoutine is a run the snapshot currently says is going.
type liveRoutine struct {
	bot, id, name, run, session string
}

// noteRoutines tells Routine about runs that started or finished since last time,
// and follows the bot's conversation while one is going so the session updates live.
func (h *Host) noteRoutines(ctx context.Context) {
	if h.cfg.Routine == nil {
		return
	}
	h.mu.Lock()
	var bots []bot
	if h.snap != nil {
		bots = make([]bot, 0, len(h.snap.bots))
		for _, b := range h.snap.bots {
			bots = append(bots, b)
		}
	}
	prev := h.routineLive
	h.mu.Unlock()

	next := map[string]liveRoutine{}
	var followBot string
	for _, b := range bots {
		for _, r := range b.Routines {
			if !r.Running || r.RunID == "" {
				continue
			}
			live := liveRoutine{bot: b.ID, id: r.ID, name: r.Name, run: r.RunID, session: r.RunSession}
			next[r.RunID] = live
			if b.Default || followBot == "" {
				followBot = b.ID
			}
			if old, ok := prev[r.RunID]; ok && old == live {
				continue
			}
			h.cfg.Routine(RoutineNote{
				Phase: "started", RunID: r.RunID, RoutineID: r.ID, Name: r.Name,
				HerSession: r.RunSession, BotID: b.ID,
			})
		}
	}
	h.mu.Lock()
	h.routineLive = next
	h.mu.Unlock()

	for id, old := range prev {
		if _, ok := next[id]; ok {
			continue
		}
		old := old
		go h.routineEnded(ctx, old)
	}
	if followBot != "" {
		h.ensureRoutineFollow(ctx, followBot)
	} else if len(prev) > 0 {
		h.stopRoutineFollow()
	}
}

func (h *Host) routineEnded(ctx context.Context, old liveRoutine) {
	tr := h.routineTranscript(ctx, old.bot, old.id, old.run)
	if h.cfg.Routine == nil {
		return
	}
	h.cfg.Routine(RoutineNote{
		Phase: "ended", RunID: old.run, RoutineID: old.id, Name: old.name,
		HerSession: old.session, BotID: old.bot, Transcript: tr,
	})
}

func (h *Host) routineTranscript(ctx context.Context, botID, routineID, runID string) json.RawMessage {
	if botID == "" || routineID == "" || runID == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := h.dial(ctx, false)
	if err != nil {
		return nil
	}
	defer conn.Close()
	res, err := callOn(ctx, conn, "bots/routine_run", map[string]any{
		"bot_id": botID, "routine_id": routineID, "run_id": runID,
	})
	if err != nil {
		return nil
	}
	var body struct {
		Transcript json.RawMessage `json:"transcript"`
	}
	if json.Unmarshal(res, &body) != nil {
		return nil
	}
	return body.Transcript
}

func (h *Host) ensureRoutineFollow(parent context.Context, botID string) {
	h.mu.Lock()
	if h.followCancel != nil || botID == "" {
		h.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	h.followGen++
	gen := h.followGen
	h.followCancel = cancel
	h.mu.Unlock()
	go h.followRoutineEvents(ctx, gen, botID)
}

func (h *Host) stopRoutineFollow() {
	h.mu.Lock()
	cancel := h.followCancel
	h.followCancel = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// followRoutineEvents attaches to the bot's conversation and forwards routine_* events.
// A second open replays what already happened, so a run that started just before we
// attached is not missed.
func (h *Host) followRoutineEvents(ctx context.Context, gen uint64, botID string) {
	defer func() {
		h.mu.Lock()
		if h.followGen == gen {
			h.followCancel = nil
		}
		h.mu.Unlock()
	}()
	conn, err := h.dial(ctx, true)
	if err != nil {
		return
	}
	defer conn.Close()
	filter := map[string]any{"exclude": []string{"text_delta", "thinking_delta", "tool_call_delta", "tool_progress"}}
	res, err := callOn(ctx, conn, "bots/open", map[string]any{
		"bot_id": botID, "history_limit": 0, "events": filter,
	})
	if err != nil {
		return
	}
	var opened struct {
		ResumeEpoch string `json:"resume_epoch"`
		Snapshot    struct {
			Session struct {
				SessionID string `json:"session_id"`
			} `json:"session"`
		} `json:"snapshot"`
	}
	_ = json.Unmarshal(res, &opened)
	if opened.ResumeEpoch != "" && opened.Snapshot.Session.SessionID != "" {
		inc, err := callOn(ctx, conn, "bots/open", map[string]any{
			"bot_id":        botID,
			"session_id":    opened.Snapshot.Session.SessionID,
			"resume_epoch":  opened.ResumeEpoch,
			"after_seq":     0,
			"history_limit": 0,
			"events":        filter,
		})
		if err == nil {
			var replay struct {
				Events []json.RawMessage `json:"events"`
			}
			if json.Unmarshal(inc, &replay) == nil {
				for _, ev := range replay.Events {
					h.emitRoutineEvent(ev)
				}
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case n, ok := <-conn.notes:
			if !ok {
				return
			}
			if n.method == "session/event" {
				var p struct {
					Event json.RawMessage `json:"event"`
				}
				if json.Unmarshal(n.params, &p) == nil {
					h.emitRoutineEvent(p.Event)
				}
			}
		}
	}
}

func (h *Host) emitRoutineEvent(raw json.RawMessage) {
	note, ok := decodeRoutineEvent(raw)
	if !ok || h.cfg.Routine == nil {
		return
	}
	h.mu.Lock()
	if live, ok := h.routineLive[note.RunID]; ok {
		if note.Name == "" {
			note.Name = live.name
		}
		if note.RoutineID == "" {
			note.RoutineID = live.id
		}
		if note.HerSession == "" {
			note.HerSession = live.session
		}
		if note.BotID == "" {
			note.BotID = live.bot
		}
	}
	h.mu.Unlock()
	h.cfg.Routine(note)
}

// decodeRoutineEvent reads a her session event. The session id and the steps are what
// the sidebar session is built from.
func decodeRoutineEvent(raw json.RawMessage) (RoutineNote, bool) {
	var ev struct {
		Type      string          `json:"type"`
		RunID     string          `json:"run_id"`
		RoutineID string          `json:"routine_id"`
		Name      string          `json:"name"`
		SessionID string          `json:"session_id"`
		Outcome   string          `json:"outcome"`
		Summary   *string         `json:"summary"`
		Event     json.RawMessage `json:"event"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.RunID == "" {
		return RoutineNote{}, false
	}
	switch ev.Type {
	case "routine_started":
		return RoutineNote{
			Phase: "started", RunID: ev.RunID, RoutineID: ev.RoutineID,
			Name: ev.Name, HerSession: ev.SessionID,
		}, true
	case "routine_event":
		return RoutineNote{Phase: "event", RunID: ev.RunID, Event: ev.Event}, true
	case "routine_ended":
		sum := ""
		if ev.Summary != nil {
			sum = *ev.Summary
		}
		return RoutineNote{Phase: "ended", RunID: ev.RunID, Outcome: ev.Outcome, Summary: sum}, true
	default:
		return RoutineNote{}, false
	}
}

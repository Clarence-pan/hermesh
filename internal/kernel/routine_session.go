package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel/store"
)

// routineRelationship 标记边栏里的定时任务会话。它不是 Her 的对话（agent 不是 her），
// 所以点开是普通会话页，能看到这次运行的过程。
const routineRelationship = "routine"

// routineDriver 是这条镜像会话的 provider 名。Native id / resume cursor 用 her 的 run id，
// 守护进程重启后还能找到同一条。
const routineDriver = "routine"

// RoutineNote 是一次定时任务运行要反映到边栏会话上的一步。
// Phase: started（出现并标为进行中）、event（一步工具或回复）、ended（结束，会话留在列表里）。
type RoutineNote struct {
	Phase      string
	RunID      string
	RoutineID  string
	Name       string
	HerSession string
	Outcome    string
	Summary    string
	// Event 是 her 的一条事件（tool_started、message_completed、tool_completed，或 transcript 里的一项）。
	Event json.RawMessage
	// Transcript 是跑完后从日志读出的步骤，用来补上实时事件没跟上的部分。
	Transcript json.RawMessage
}

// routineMirror 是一次运行在本进程里的索引。会话本身在库里，这里只记“已经结束”，
// 避免结束后迟到的 started 又把它标回进行中。
type routineMirror struct {
	sessionID string
	runID     string // hermesh 的 run id
	ended     bool
}

// SyncRoutineRun 把一次定时任务反映成一条 hermesh 会话：进行中出现在列表里，
// 点开能看到工具和回复；结束后仍留在列表里，关系仍是 routine（时钟标记还在）。
// 不启动任何 provider。
func (e *Engine) SyncRoutineRun(ctx context.Context, note RoutineNote) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	note.RunID = strings.TrimSpace(note.RunID)
	if note.RunID == "" {
		return connect.NewError(connect.CodeInvalidArgument, errRoutineRunID)
	}
	e.routineMu.Lock()
	events, err := e.syncRoutineLocked(note)
	e.routineMu.Unlock()
	if err != nil {
		return err
	}
	e.publish(events, nil)
	return nil
}

var errRoutineRunID = errString("routine run id is required")

type errString string

func (e errString) Error() string { return string(e) }

func (e *Engine) syncRoutineLocked(note RoutineNote) ([]*sessionv1.SessionEvent, error) {
	m := e.routineRuns[note.RunID]
	if m == nil {
		if id := e.SessionOfNative(routineDriver, note.RunID); id != "" {
			sess, err := e.st.Session(id)
			if err != nil {
				return nil, err
			}
			m = &routineMirror{sessionID: id, runID: sess.ActiveRunId}
			if sess.Status != sessionv1.SessionStatus_SESSION_STATUS_RUNNING && sess.ActiveRunId == "" {
				m.ended = true
			}
			if m.runID == "" {
				runs, err := e.st.Runs(id)
				if err != nil {
					return nil, err
				}
				if len(runs) > 0 {
					m.runID = runs[len(runs)-1].RunId
				}
			}
		}
	}
	events, err := e.st.Mutate(func(tx *store.Tx) error {
		var err error
		if m == nil {
			m, err = e.createRoutine(tx, note)
			if err != nil {
				return err
			}
		} else if _, err = e.bindRoutineSession(tx, m, note); err != nil {
			return err
		}
		sess, err := tx.GetSession(m.sessionID)
		if err != nil {
			return err
		}
		run, err := tx.GetRun(m.runID)
		if err != nil {
			return err
		}
		switch note.Phase {
		case "event":
			if err := e.applyRoutinePayload(tx, m, sess, run, note.Event); err != nil {
				return err
			}
		case "ended":
			if err := e.applyRoutineTranscript(tx, m, sess, run, note.Transcript); err != nil {
				return err
			}
			if err := e.finishRoutine(tx, m, sess, run, note); err != nil {
				return err
			}
		default:
			// started，或没有 phase：保证会话在，并把 her 的会话号补上。
			if err := e.touchRoutine(tx, m, sess, note); err != nil {
				return err
			}
		}
		if err := putSessionSynced(tx, sess); err != nil {
			return err
		}
		ev := &sessionv1.SessionEvent{SessionId: sess.SessionId, Type: "session.updated", Session: sess, Run: run}
		if err := tx.AppendEvent(ev); err != nil {
			return err
		}
		// AppendEvent 分配了 seq；再写一次会话，列表和库里的序号一致。
		return tx.PutSession(ev.Session)
	})
	if err != nil {
		return nil, err
	}
	if m != nil {
		e.routineRuns[note.RunID] = m
	}
	return events, nil
}

func (e *Engine) createRoutine(tx *store.Tx, note RoutineNote) (*routineMirror, error) {
	now := timestamppb.Now()
	sessionID := e.newSessionID()
	runID := newID("run")
	title := routineTitle(note.Name)
	actor := &sessionv1.Actor{Kind: sessionv1.ActorKind_ACTOR_KIND_OWNER, Id: "owner"}
	scratchPath := ""
	if dir, err := e.allocScratchWorkdir(sessionID); err == nil {
		scratchPath = dir
	}
	sess := &sessionv1.Session{
		SessionId:    sessionID,
		MachineId:    e.currentMachineID(),
		ProjectId:    ScratchProjectID,
		Title:        title,
		TitleRenamed: true,
		TitleState:   sessionv1.TitleState_TITLE_STATE_LOCKED,
		Status:       sessionv1.SessionStatus_SESSION_STATUS_RUNNING,
		CreatedBy:    "owner",
		Actor:        actor,
		CreatedAt:    now,
		Lineage:      &sessionv1.SessionLineage{Relationship: routineRelationship},
		WorkspaceStrategy: &sessionv1.WorkspaceStrategy{
			Mode:         identityv1.Workspace_WORKSPACE_IN_PLACE,
			WorktreePath: scratchPath,
		},
		Progress:    &sessionv1.SessionProgress{TurnCount: 1, TurnStartedAt: now},
		ActiveRunId: runID,
	}
	run := &sessionv1.Run{
		RunId:     runID,
		SessionId: sessionID,
		Ordinal:   1,
		Status:    sessionv1.RunStatus_RUN_STATUS_RUNNING,
		Author:    actor,
		Prompt:    title,
		StartedAt: now,
	}
	ps := &sessionv1.ProviderSession{
		ProviderSessionId: newID("ps"),
		SessionId:         sessionID,
		Driver:            routineDriver,
		NativeSessionId:   firstNonEmptyTrimmed(note.HerSession, note.RunID),
		ResumeCursor:      note.RunID,
	}
	sess.ActiveProviderSessionId = ps.ProviderSessionId
	sess.ProviderSessionRef = note.RunID
	if err := putSessionSynced(tx, sess); err != nil {
		return nil, err
	}
	if err := tx.PutRun(run); err != nil {
		return nil, err
	}
	if err := tx.PutProviderSession(ps); err != nil {
		return nil, err
	}
	notice := &sessionv1.TurnItem{
		ItemId:    routineItemID("note", note.RunID),
		SessionId: sessionID,
		RunId:     runID,
		Kind:      sessionv1.TurnItemKind_TURN_ITEM_KIND_SYSTEM_NOTICE,
		Status:    "completed",
		Text:      title,
		Code:      routineRelationship,
		Actor:     actor,
	}
	if err := tx.PutTurnItem(notice); err != nil {
		return nil, err
	}
	if err := tx.AppendEvent(&sessionv1.SessionEvent{
		SessionId: sessionID,
		Type:      "session.created",
		Session:   sess,
		Run:       run,
		Item:      notice,
	}); err != nil {
		return nil, err
	}
	return &routineMirror{sessionID: sessionID, runID: runID}, nil
}

// bindRoutineSession 补上 her 的会话号，并在还没结束时保持进行中。
func (e *Engine) bindRoutineSession(tx *store.Tx, m *routineMirror, note RoutineNote) (*routineMirror, error) {
	if note.HerSession == "" {
		return m, nil
	}
	pss, err := tx.ProviderSessions(m.sessionID)
	if err != nil {
		return nil, err
	}
	for _, ps := range pss {
		if ps.Driver == routineDriver && ps.NativeSessionId != note.HerSession {
			ps.NativeSessionId = note.HerSession
			if err := tx.PutProviderSession(ps); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

func (e *Engine) touchRoutine(tx *store.Tx, m *routineMirror, sess *sessionv1.Session, note RoutineNote) error {
	if title := routineTitle(note.Name); title != "" && (sess.Title == "" || sess.Title == "Scheduled task") && note.Name != "" {
		sess.Title = title
		sess.TitleRenamed = true
		sess.TitleState = sessionv1.TitleState_TITLE_STATE_LOCKED
	}
	if m.ended {
		return nil
	}
	sess.Status = sessionv1.SessionStatus_SESSION_STATUS_RUNNING
	sess.ActiveRunId = m.runID
	if sess.Progress == nil {
		sess.Progress = &sessionv1.SessionProgress{}
	}
	if sess.Progress.TurnStartedAt == nil {
		sess.Progress.TurnStartedAt = timestamppb.Now()
	}
	sess.Progress.TurnCount = 1
	return nil
}

func (e *Engine) applyRoutineTranscript(tx *store.Tx, m *routineMirror, sess *sessionv1.Session, run *sessionv1.Run, raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	for _, item := range items {
		if err := e.applyRoutinePayload(tx, m, sess, run, item); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) applyRoutinePayload(tx *store.Tx, m *routineMirror, sess *sessionv1.Session, run *sessionv1.Run, raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var ev struct {
		Type      string          `json:"type"`
		CallID    string          `json:"call_id"`
		Name      string          `json:"name"`
		Title     string          `json:"title"`
		Args      json.RawMessage `json:"args"`
		MessageID string          `json:"message_id"`
		Message   json.RawMessage `json:"message"`
		Result    json.RawMessage `json:"result"`
		// routine_event 套着一条内部事件。
		Event json.RawMessage `json:"event"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil
	}
	if ev.Type == "routine_event" && len(ev.Event) > 0 {
		return e.applyRoutinePayload(tx, m, sess, run, ev.Event)
	}
	switch ev.Type {
	case "tool_started":
		return e.upsertRoutineTool(tx, m, sess, run, ev.CallID, ev.Name, ev.Title, ev.Args, "", false, false)
	case "tool_completed", "tool_result":
		out, isErr, name := toolResultText(ev.Result)
		if ev.Name != "" {
			name = ev.Name
		}
		return e.upsertRoutineTool(tx, m, sess, run, ev.CallID, name, ev.Title, nil, out, true, isErr)
	case "message_completed", "message":
		role, text := messageText(ev.Message)
		if role == "user" || strings.TrimSpace(text) == "" {
			return nil
		}
		id := ev.MessageID
		if id == "" {
			id = "m_" + routineItemID("x", text)
		}
		item := &sessionv1.TurnItem{
			ItemId:    routineItemID("msg", id),
			SessionId: m.sessionID,
			RunId:     m.runID,
			Kind:      sessionv1.TurnItemKind_TURN_ITEM_KIND_ASSISTANT_MESSAGE,
			Status:    "completed",
			Text:      clip(text, 8000),
		}
		if err := tx.PutTurnItem(item); err != nil {
			return err
		}
		return tx.AppendEvent(&sessionv1.SessionEvent{
			SessionId: m.sessionID, Type: "item.updated", Session: sess, Run: run, Item: item,
		})
	default:
		return nil
	}
}

func (e *Engine) upsertRoutineTool(tx *store.Tx, m *routineMirror, sess *sessionv1.Session, run *sessionv1.Run, callID, name, title string, args json.RawMessage, output string, done, failed bool) error {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return nil
	}
	status := "running"
	if done {
		status = "completed"
		if failed {
			status = "failed"
		}
	}
	label := firstNonEmptyTrimmed(title, name)
	item := &sessionv1.TurnItem{
		ItemId:    routineItemID("tool", callID),
		SessionId: m.sessionID,
		RunId:     m.runID,
		Kind:      sessionv1.TurnItemKind_TURN_ITEM_KIND_TOOL_CALL,
		Status:    status,
		ToolName:  name,
		Text:      label,
		Command:   label,
		Output:    clip(output, 8000),
	}
	if len(args) > 0 && string(args) != "null" {
		item.Input = clip(string(args), 4000)
	}
	if err := tx.PutTurnItem(item); err != nil {
		return err
	}
	return tx.AppendEvent(&sessionv1.SessionEvent{
		SessionId: m.sessionID, Type: "item.updated", Session: sess, Run: run, Item: item,
	})
}

func (e *Engine) finishRoutine(tx *store.Tx, m *routineMirror, sess *sessionv1.Session, run *sessionv1.Run, note RoutineNote) error {
	m.ended = true
	now := timestamppb.Now()
	run.CompletedAt = now
	switch note.Outcome {
	case "failed":
		run.Status = sessionv1.RunStatus_RUN_STATUS_FAILED
		sess.Status = sessionv1.SessionStatus_SESSION_STATUS_CRASHED
	case "interrupted":
		run.Status = sessionv1.RunStatus_RUN_STATUS_INTERRUPTED
		sess.Status = sessionv1.SessionStatus_SESSION_STATUS_IDLE
	default:
		run.Status = sessionv1.RunStatus_RUN_STATUS_COMPLETED
		sess.Status = sessionv1.SessionStatus_SESSION_STATUS_IDLE
	}
	if err := tx.PutRun(run); err != nil {
		return err
	}
	if _, err := tx.SettleRunItems(m.sessionID, m.runID, "completed"); err != nil {
		return err
	}
	sess.ActiveRunId = ""
	if sess.Progress == nil {
		sess.Progress = &sessionv1.SessionProgress{}
	}
	sess.Progress.CurrentTool = ""
	sess.Progress.Phase = ""
	if s := clip(note.Summary, 240); s != "" {
		sess.Progress.LastMessageExcerpt = s
	}
	// 关系保持 routine：结束后仍用时钟标记，方便回头看这次定时任务。
	if sess.Lineage == nil {
		sess.Lineage = &sessionv1.SessionLineage{}
	}
	sess.Lineage.Relationship = routineRelationship
	return nil
}

func routineTitle(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Scheduled task"
	}
	return clip(name, 80)
}

func routineItemID(kind, id string) string {
	var b strings.Builder
	b.WriteString("rti_")
	b.WriteString(kind)
	b.WriteByte('_')
	n := 0
	for _, r := range id {
		if n > 96 {
			break
		}
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		n++
	}
	if n == 0 {
		b.WriteByte('x')
	}
	return b.String()
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

func messageText(raw json.RawMessage) (role, text string) {
	if len(raw) == 0 {
		return "", ""
	}
	var m struct {
		Role string `json:"role"`
	}
	_ = json.Unmarshal(raw, &m)
	return m.Role, jsonTexts(raw)
}

func toolResultText(raw json.RawMessage) (text string, isErr bool, name string) {
	if len(raw) == 0 {
		return "", false, ""
	}
	var m struct {
		IsError  bool   `json:"is_error"`
		ToolName string `json:"tool_name"`
	}
	_ = json.Unmarshal(raw, &m)
	return jsonTexts(raw), m.IsError, m.ToolName
}

// jsonTexts 取出内容里 type=text 的文字。her 的消息和工具结果都是这种形状。
func jsonTexts(raw json.RawMessage) string {
	var node any
	if json.Unmarshal(raw, &node) != nil {
		return ""
	}
	var parts []string
	var walk func(any)
	walk = func(n any) {
		switch t := n.(type) {
		case map[string]any:
			if t["type"] == "text" {
				if s, ok := t["text"].(string); ok && strings.TrimSpace(s) != "" {
					parts = append(parts, s)
				}
				return
			}
			if c, ok := t["content"]; ok {
				walk(c)
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(node)
	return strings.Join(parts, "\n")
}

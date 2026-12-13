package hub

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hermeshai/hermesh/internal/channel"
)

// renderer turns one conversation's events into what the place sees (docs/her-channels.md §4.4):
// a progress message for a turn someone there started, Her's messages, her questions with
// buttons, approvals for the owner, and the progress message closed when the turn ends.
type renderer struct {
	kind  string
	place channel.Place
	key   string // the place's key
	// main: the owner's direct chat, which is her main conversation, where turns the owner
	// starts in the app are not the channel's.
	main  bool
	owner channel.Person
	caps  channel.Capabilities
	// refs looks up a message handed to Her by its number.
	refs func(num string) (ref, bool)
	// token makes a button's token.
	token func() string

	turn *turnState
	// user is a person's message that arrived before its task said it started.
	user *userMsg
	// approvals are the keys of approval messages, by call (agent/call).
	approvals map[string]string
}

type turnState struct {
	id      string
	decided bool
	show    bool
	// asker is who asked; anchor the id of their message, or anchorKey the key of the bot's
	// message that stands for it (the owner's words, from the app).
	asker     string
	anchor    string
	anchorKey string
	progress  string // the progress message's key; "" for none
	stop      string // its stop button's token
	step      string
	dirty     bool
	lastEdit  time.Time
	started   time.Time
}

type userMsg struct {
	text string
}

// effect is something the renderer asks for: an op for the outbox, buttons to keep.
type effect struct {
	op      *op
	buttons map[string]*button
}

// herEv is what the renderer reads of an event of Her's.
type herEv struct {
	Type    string          `json:"type"`
	TaskID  string          `json:"task_id"`
	Trigger string          `json:"trigger"`
	CallID  string          `json:"call_id"`
	AgentID string          `json:"agent_id"`
	Name    string          `json:"name"`
	Title   string          `json:"title"`
	Args    json.RawMessage `json:"args"`
	Summary string          `json:"summary"`
	Reason  string          `json:"reason"`
	Event   json.RawMessage `json:"event"`
	Message *struct {
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
	Mail     json.RawMessage `json:"mail"`
	Decision *struct {
		Type string `json:"type"`
	} `json:"decision"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// sendArgs are send_to_user's arguments.
type sendArgs struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	ReplyTo string `json:"reply_to"`
	Files   []struct {
		Path string `json:"path"`
	} `json:"files"`
	Options []struct {
		Label string `json:"label"`
	} `json:"options"`
}

const progressEvery = 2 * time.Second

// take is one event, at now.
func (r *renderer) take(raw json.RawMessage, now time.Time) []effect {
	var ev herEv
	if json.Unmarshal(raw, &ev) != nil {
		return nil
	}
	switch ev.Type {
	case "task_started":
		r.turn = &turnState{id: ev.TaskID, started: now}
		if ev.Trigger == "mail" {
			// A report woke her: what she says of it is said here, as news.
			r.turn.decided, r.turn.show = true, true
			return nil
		}
		if u := r.user; u != nil {
			r.user = nil
			return r.userMessage(u.text, now)
		}
	case "message_completed":
		if ev.Message == nil || ev.Message.Role != "user" || len(ev.Mail) > 0 {
			return nil
		}
		var parts []string
		for _, c := range ev.Message.Content {
			if c.Type == "text" {
				parts = append(parts, c.Text)
			}
		}
		text := strings.Join(parts, "\n")
		if r.turn == nil {
			r.user = &userMsg{text: text}
			return nil
		}
		return r.userMessage(text, now)
	case "tool_started":
		if ev.Name == "send_to_user" {
			return r.send(ev.Args, now)
		}
		if t := r.turn; t != nil && t.show {
			if s := strings.TrimSpace(ev.Title); s != "" {
				t.step, t.dirty = firstLine(s), true
				return r.tick(now)
			}
		}
	case "approval_requested":
		return r.approval("", ev)
	case "approval_resolved":
		return r.resolved("", ev)
	case "agent_event":
		var inner herEv
		if json.Unmarshal(ev.Event, &inner) != nil {
			return nil
		}
		switch inner.Type {
		case "approval_requested":
			return r.approval(ev.AgentID, inner)
		case "approval_resolved":
			return r.resolved(ev.AgentID, inner)
		}
	case "task_completed", "task_failed", "task_interrupted":
		t := r.turn
		r.turn = nil
		if t == nil || t.progress == "" {
			return nil
		}
		out := channel.Out{Kind: channel.Progress, Muted: true}
		switch ev.Type {
		case "task_completed":
			out.Title, out.Text = "已完成", fmt.Sprintf("用时 %s", took(now.Sub(t.started)))
		case "task_failed":
			msg := "出了点问题"
			if ev.Error != nil && strings.TrimSpace(ev.Error.Message) != "" {
				msg = firstLine(ev.Error.Message)
			}
			out.Title, out.Text = "没能完成", msg
		default:
			out.Title, out.Text = "已停止", fmt.Sprintf("用时 %s", took(now.Sub(t.started)))
		}
		return []effect{{op: &op{Kind: "edit", Key: t.progress, Out: out}, buttons: map[string]*button{t.stop: nil}}}
	}
	return nil
}

// userMessage is a message that joined the conversation: one handed over from the place, or the
// owner's from the app.
func (r *renderer) userMessage(text string, now time.Time) []effect {
	t := r.turn
	_, num, ok := parseHeader(text)
	var rf ref
	if ok {
		rf, ok = r.refs(num)
	}
	if ok {
		t.asker, t.anchor, t.anchorKey = rf.From, rf.Message, ""
		if !t.decided {
			t.decided, t.show = true, true
			return r.startProgress(now)
		}
		return nil
	}
	if r.main {
		// The owner, in the app: their own conversation there.
		if !t.decided {
			t.decided = true
		}
		return nil
	}
	if machineMade.MatchString(text) {
		// News the machine woke Her with, such as a session's she started from here: what she
		// makes of it goes to the place, which nobody here asked.
		if !t.decided {
			t.decided, t.show = true, true
			t.anchor, t.anchorKey = "", ""
			return r.startProgress(now)
		}
		return nil
	}
	// The owner wrote from the app: the people here see it, as theirs (docs/her-channels.md §4.6).
	key := "o:" + t.id + ":" + fmt.Sprint(now.UnixNano())
	t.asker, t.anchor, t.anchorKey = r.owner.ID, "", key
	title := "主人"
	if r.owner.Name != "" {
		title = r.owner.Name + "（主人）"
	}
	out := []effect{{op: &op{Kind: "send", Key: key, Out: channel.Out{Kind: channel.Notice, Title: title, Text: strings.TrimSpace(text)}}}}
	if !t.decided {
		t.decided, t.show = true, true
		out = append(out, r.startProgress(now)...)
	}
	return out
}

// machineMade is a message the machine wrote, not a person: it starts with a tag of its own,
// such as <session_news …>.
var machineMade = regexp.MustCompile(`^\s*<[a-z_]+[ >]`)

func (r *renderer) startProgress(now time.Time) []effect {
	t := r.turn
	if !r.caps.Edit {
		return nil
	}
	t.progress = "p:" + t.id
	t.stop = r.token()
	t.lastEdit = now
	o := &op{Kind: "send", Key: t.progress, Out: channel.Out{Kind: channel.Progress, Title: "处理中", Text: "正在处理…"}}
	if r.caps.Buttons {
		o.Out.Buttons = []channel.Button{{Label: "停止", Token: t.stop, Style: channel.Danger}}
	}
	r.quote(o, "")
	return []effect{{op: o, buttons: map[string]*button{t.stop: {Place: r.key, Action: "stop", Asker: t.asker, Msg: t.progress, Turn: t.id}}}}
}

// tick edits the progress message when there is news and the last edit is long enough ago.
func (r *renderer) tick(now time.Time) []effect {
	t := r.turn
	if t == nil || !t.dirty || t.progress == "" || now.Sub(t.lastEdit) < progressEvery {
		return nil
	}
	t.dirty, t.lastEdit = false, now
	out := channel.Out{Kind: channel.Progress, Title: "处理中", Text: "正在：" + t.step}
	if r.caps.Buttons {
		out.Buttons = []channel.Button{{Label: "停止", Token: t.stop, Style: channel.Danger}}
	}
	return []effect{{op: &op{Kind: "edit", Key: t.progress, Out: out}}}
}

// quote makes o quote the message it answers: the one Her names (num), else the one the turn
// is about. In a direct chat there is only one person to answer, and nothing is quoted unless
// Her names a message.
func (r *renderer) quote(o *op, num string) {
	if num != "" {
		if rf, ok := r.refs(num); ok {
			o.Out.ReplyTo = rf.Message
			return
		}
	}
	t := r.turn
	if t == nil || r.place.Kind != channel.Group {
		return
	}
	if t.anchor != "" {
		o.Out.ReplyTo = t.anchor
	} else if t.anchorKey != "" {
		o.ReplyKey = t.anchorKey
	}
}

// shown says whether what happens in the conversation now is the place's to see.
func (r *renderer) shown() bool {
	if r.turn != nil {
		return r.turn.show || !r.turn.decided && !r.main
	}
	return !r.main
}

func (r *renderer) send(raw json.RawMessage, now time.Time) []effect {
	if !r.shown() {
		return nil
	}
	var a sendArgs
	if json.Unmarshal(raw, &a) != nil {
		return nil
	}
	text := strings.TrimSpace(a.Text)
	key := fmt.Sprintf("s:%d", now.UnixNano())
	o := &op{Kind: "send", Key: key}
	var effects []effect
	switch a.Type {
	case "question":
		o.Out = channel.Out{Kind: channel.Question, Text: text}
		btns := map[string]*button{}
		asker := ""
		turn := ""
		if r.turn != nil {
			asker, turn = r.turn.asker, r.turn.id
		}
		for i, opt := range a.Options {
			label := strings.TrimSpace(opt.Label)
			if label == "" {
				continue
			}
			if !r.caps.Buttons {
				o.Out.Text += fmt.Sprintf("\n%d. %s", i+1, label)
				continue
			}
			tok := r.token()
			o.Out.Buttons = append(o.Out.Buttons, channel.Button{Label: label, Token: tok})
			btns[tok] = &button{Place: r.key, Action: "answer", Label: label, Text: text, Asker: asker, Msg: key, Turn: turn}
		}
		effects = append(effects, effect{op: o, buttons: btns})
	case "card":
		o.Out = channel.Out{Kind: channel.Notice, Text: strings.TrimSpace(text + "\n\n（这一步要在 Hermesh 里处理。）")}
		effects = append(effects, effect{op: o})
	default:
		o.Out = channel.Out{Kind: channel.Reply, Text: text}
		for _, f := range a.Files {
			if p := strings.TrimSpace(f.Path); p != "" {
				o.Out.Files = append(o.Out.Files, channel.OutFile{Path: p, Name: baseName(p), Image: isImage(p)})
			}
		}
		if text == "" && len(o.Out.Files) == 0 {
			return nil
		}
		effects = append(effects, effect{op: o})
	}
	r.quote(o, strings.TrimSpace(a.ReplyTo))
	return effects
}

func callKey(agent, call string) string {
	if agent == "" {
		return call
	}
	return agent + "/" + call
}

func (r *renderer) approval(agent string, ev herEv) []effect {
	if !r.shown() && !(agent != "" && !r.main) {
		return nil
	}
	ck := callKey(agent, ev.CallID)
	if _, ok := r.approvals[ck]; ok {
		return nil
	}
	key := "a:" + ck
	r.approvals[ck] = key
	text := strings.TrimSpace(ev.Summary)
	if text == "" {
		text = ev.Name
	}
	if reason := strings.TrimSpace(ev.Reason); reason != "" {
		text += "\n\n" + reason
	}
	if !r.main {
		owner := r.owner.Name
		if owner == "" {
			owner = "主人"
		}
		text += "\n\n只有" + owner + "的批准有效。"
	}
	o := &op{Kind: "send", Key: key, Out: channel.Out{Kind: channel.Approval, Title: "需要批准", Text: text}}
	btns := map[string]*button{}
	if r.caps.Buttons {
		allow, deny := r.token(), r.token()
		o.Out.Buttons = []channel.Button{{Label: "允许", Token: allow, Style: channel.Primary}, {Label: "拒绝", Token: deny, Style: channel.Danger}}
		btns[allow] = &button{Place: r.key, Action: "allow", Call: ev.CallID, Agent: agent, Msg: key}
		btns[deny] = &button{Place: r.key, Action: "deny", Call: ev.CallID, Agent: agent, Msg: key}
	} else {
		o.Out.Text += "\n\n请在 Hermesh 里批准。"
	}
	r.quote(o, "")
	return []effect{{op: o, buttons: btns}}
}

func (r *renderer) resolved(agent string, ev herEv) []effect {
	ck := callKey(agent, ev.CallID)
	key, ok := r.approvals[ck]
	if !ok {
		return nil
	}
	delete(r.approvals, ck)
	title := "已允许"
	if ev.Decision != nil && (ev.Decision.Type == "deny" || ev.Decision.Type == "abort") {
		title = "已拒绝"
	}
	if !r.caps.Edit {
		return []effect{{op: &op{Kind: "send", Key: key + ":done", Out: channel.Out{Kind: channel.Notice, Text: title}}, buttons: closeButtons(key)}}
	}
	return []effect{{op: &op{Kind: "edit", Key: key, Out: channel.Out{Kind: channel.Approval, Title: title, Muted: true}}, buttons: closeButtons(key)}}
}

// closeButtons asks for the buttons on the message with key to be closed.
func closeButtons(key string) map[string]*button {
	return map[string]*button{"msg:" + key: nil}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}

func took(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()+0.5))
	}
	return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func isImage(p string) bool {
	switch strings.ToLower(p[strings.LastIndexByte(p, '.')+1:]) {
	case "png", "jpg", "jpeg", "gif", "webp":
		return true
	}
	return false
}

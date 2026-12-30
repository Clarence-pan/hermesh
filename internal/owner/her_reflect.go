package owner

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/oklog/ulid/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	localv1 "github.com/hermeshai/hermesh/gen/go/hermesh/local/v1"
	machinev1 "github.com/hermeshai/hermesh/gen/go/hermesh/machine/v1"
	"github.com/hermeshai/hermesh/internal/herhost"
	"github.com/hermeshai/hermesh/internal/herreflect"
)

// 反思运行：扫描多环境 JSONL，再拉起只读 her exec，事件推进 Watch 流。

type reflectionRun struct {
	id           string
	cancel       context.CancelFunc
	mu           sync.Mutex
	events       []*localv1.HerReflectionEvent
	subs         []chan *localv1.HerReflectionEvent
	done         bool
	sessionID    string
	corpus       string
	isolatedHome string
	lastReport   string
	follow       chan string
}

type reflectionHub struct {
	mu   sync.Mutex
	runs map[string]*reflectionRun
}

func (o *Owner) reflectHub() *reflectionHub {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.reflect == nil {
		o.reflect = &reflectionHub{runs: map[string]*reflectionRun{}}
	}
	return o.reflect
}

func (o *Owner) GetHerReflectionScope(ctx context.Context) (*localv1.GetHerReflectionScopeResponse, error) {
	machines, err := o.machines(ctx)
	if err != nil {
		return nil, err
	}
	o.withHer(machines)
	res := &localv1.GetHerReflectionScopeResponse{}
	for _, m := range machines {
		her := m.GetHer()
		if her == nil || (!her.GetEnabled() && !her.GetData()) {
			continue
		}
		env := &localv1.HerReflectionEnvironment{
			MachineId:   m.GetMachineId(),
			MachineName: m.GetMachineName(),
			Local:       m.GetLocal(),
			Online:      m.GetOnline() || m.GetLocal(),
			HerEnabled:  true,
		}
		if w, err := o.herReflectionWatermark(ctx, m.GetMachineId()); err == nil && w != nil {
			env.LastScanAt = w.LastScanAt
			env.LastSessionCount = w.LastSessionCount
		}
		res.Environments = append(res.Environments, env)
	}
	return res, nil
}

func (o *Owner) herReflectionWatermark(ctx context.Context, machineID string) (*machinev1.GetHerReflectionWatermarkResponse, error) {
	if l := o.local(); l != nil && l.MachineID() == machineID {
		return l.HerReflectionWatermark()
	}
	n, err := o.machineClient(ctx, machineID)
	if err != nil {
		return nil, err
	}
	return n.Admin.GetHerReflectionWatermark(ctx, &machinev1.GetHerReflectionWatermarkRequest{})
}

func (o *Owner) scanHerSessions(ctx context.Context, machineID string, req *machinev1.ScanHerSessionsRequest) (*machinev1.ScanHerSessionsResponse, error) {
	if l := o.local(); l != nil && l.MachineID() == machineID {
		return l.ScanHerSessions(ctx, req)
	}
	n, err := o.machineClient(ctx, machineID)
	if err != nil {
		return nil, err
	}
	return n.Admin.ScanHerSessions(ctx, req)
}

func (o *Owner) setHerReflectionWatermark(ctx context.Context, machineID string, at time.Time, count int) error {
	if l := o.local(); l != nil && l.MachineID() == machineID {
		return l.SetHerReflectionWatermark(at, count)
	}
	n, err := o.machineClient(ctx, machineID)
	if err != nil {
		return err
	}
	_, err = n.Admin.SetHerReflectionWatermark(ctx, &machinev1.SetHerReflectionWatermarkRequest{
		LastScanAt:       timestamppb.New(at),
		LastSessionCount: int32(count),
	})
	return err
}

func (o *Owner) StartHerReflection(ctx context.Context, req *localv1.StartHerReflectionRequest) (*localv1.StartHerReflectionResponse, error) {
	scope, err := o.GetHerReflectionScope(ctx)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range req.GetMachineIds() {
		want[id] = true
	}
	var targets []*localv1.HerReflectionEnvironment
	for _, env := range scope.Environments {
		if len(want) == 0 || want[env.MachineId] {
			targets = append(targets, env)
		}
	}
	if len(targets) == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Her environment to scan"))
	}

	runCtx, cancel := context.WithCancel(context.Background())
	run := &reflectionRun{
		id:     ulid.Make().String(),
		cancel: cancel,
		follow: make(chan string, 8),
	}
	hub := o.reflectHub()
	hub.mu.Lock()
	hub.runs[run.id] = run
	hub.mu.Unlock()

	go o.runHerReflection(runCtx, run, targets, req)
	return &localv1.StartHerReflectionResponse{RunId: run.id}, nil
}

func (o *Owner) WatchHerReflection(ctx context.Context, runID string, send func(*localv1.HerReflectionEvent) error) error {
	hub := o.reflectHub()
	hub.mu.Lock()
	run := hub.runs[runID]
	hub.mu.Unlock()
	if run == nil {
		return connect.NewError(connect.CodeNotFound, errors.New("no reflection run"))
	}
	ch := make(chan *localv1.HerReflectionEvent, 32)
	run.mu.Lock()
	past := append([]*localv1.HerReflectionEvent(nil), run.events...)
	done := run.done
	if !done {
		run.subs = append(run.subs, ch)
	}
	run.mu.Unlock()
	for _, ev := range past {
		if err := send(ev); err != nil {
			return err
		}
	}
	if done {
		return nil
	}
	defer func() {
		run.mu.Lock()
		for i, s := range run.subs {
			if s == ch {
				run.subs = append(run.subs[:i], run.subs[i+1:]...)
				break
			}
		}
		run.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if err := send(ev); err != nil {
				return err
			}
			if ev.Kind == "done" || ev.Kind == "error" {
				return nil
			}
		}
	}
}

func (o *Owner) SendHerReflection(runID, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("empty follow-up"))
	}
	hub := o.reflectHub()
	hub.mu.Lock()
	run := hub.runs[runID]
	hub.mu.Unlock()
	if run == nil {
		return connect.NewError(connect.CodeNotFound, errors.New("no reflection run"))
	}
	run.emit(&localv1.HerReflectionEvent{RunId: runID, Kind: "user", Text: text})
	select {
	case run.follow <- text:
		return nil
	default:
		return connect.NewError(connect.CodeResourceExhausted, errors.New("follow-up queue is full"))
	}
}

func (o *Owner) StopHerReflection(runID string) error {
	hub := o.reflectHub()
	hub.mu.Lock()
	run := hub.runs[runID]
	hub.mu.Unlock()
	if run == nil {
		return connect.NewError(connect.CodeNotFound, errors.New("no reflection run"))
	}
	run.cancel()
	return nil
}

func (r *reflectionRun) emit(ev *localv1.HerReflectionEvent) {
	if ev.RunId == "" {
		ev.RunId = r.id
	}
	r.mu.Lock()
	r.events = append(r.events, ev)
	subs := append([]chan *localv1.HerReflectionEvent(nil), r.subs...)
	if ev.Kind == "done" || ev.Kind == "error" {
		r.done = true
	}
	r.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (o *Owner) runHerReflection(ctx context.Context, run *reflectionRun, targets []*localv1.HerReflectionEnvironment, req *localv1.StartHerReflectionRequest) {
	defer run.cancel()
	run.emit(&localv1.HerReflectionEvent{Kind: "progress", Text: "Scanning Her session logs"})

	until := time.Now().UTC()
	var scans []herreflect.EnvScan
	counts := map[string]int{}
	for _, env := range targets {
		if ctx.Err() != nil {
			run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: "stopped"})
			return
		}
		if !env.GetOnline() && !env.GetLocal() {
			run.emit(&localv1.HerReflectionEvent{Kind: "progress", Text: env.MachineName + " is offline; skipped"})
			continue
		}
		since := time.Time{}
		switch req.GetTimeMode() {
		case localv1.HerReflectionTimeMode_HER_REFLECTION_TIME_MODE_SINCE_DATE:
			if req.GetSince() != nil {
				since = req.GetSince().AsTime()
			}
		default:
			if env.LastScanAt != nil {
				since = env.LastScanAt.AsTime()
			}
		}
		scanReq := &machinev1.ScanHerSessionsRequest{Until: timestamppb.New(until)}
		if !since.IsZero() {
			scanReq.Since = timestamppb.New(since)
		}
		run.emit(&localv1.HerReflectionEvent{Kind: "tool", ToolName: "scan_sessions", ToolStatus: "running", Text: env.MachineName})
		got, err := o.scanHerSessions(ctx, env.MachineId, scanReq)
		if err != nil {
			run.emit(&localv1.HerReflectionEvent{Kind: "tool", ToolName: "scan_sessions", ToolStatus: "failed", Text: env.MachineName + ": " + err.Error()})
			run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
			return
		}
		run.emit(&localv1.HerReflectionEvent{Kind: "tool", ToolName: "scan_sessions", ToolStatus: "done", Text: fmt.Sprintf("%s: %d sessions", env.MachineName, got.SessionCount)})
		counts[env.MachineId] = int(got.SessionCount)
		scans = append(scans, scanFromProto(env, got))
	}
	if len(scans) == 0 {
		run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: "no online Her environment to scan"})
		return
	}

	corpusDir, err := os.MkdirTemp("", "her-reflection-*")
	if err != nil {
		run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
		return
	}
	run.corpus = corpusDir
	defer os.RemoveAll(corpusDir)
	if err := herhost.WriteCorpusJailMarker(corpusDir); err != nil {
		run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
		return
	}
	corpus := herreflect.CorpusMarkdown(scans)
	if err := os.WriteFile(filepath.Join(corpusDir, "CORPUS.md"), []byte(corpus), 0o600); err != nil {
		run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
		return
	}
	realHome := herhost.DefaultHerHome()
	if l := o.local(); l != nil && l.HerHome() != "" {
		realHome = l.HerHome()
	}
	isolated, err := herhost.PrepareIsolatedHome(realHome)
	if err != nil {
		run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
		return
	}
	run.isolatedHome = isolated
	defer os.RemoveAll(isolated)
	run.emit(&localv1.HerReflectionEvent{Kind: "finding", Text: fmt.Sprintf("Collected %d environments into a read-only corpus", len(scans))})

	prompt := herreflect.Prompt
	if extra := strings.TrimSpace(req.GetExtraInstructions()); extra != "" {
		prompt += "\n\nOwner instructions:\n" + extra
	}

	report, err := o.runReflectionAgent(ctx, run, corpusDir, prompt, scans)
	if err != nil {
		if ctx.Err() != nil {
			run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: "stopped"})
			return
		}
		run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
		return
	}

	updated := true
	now := time.Now().UTC()
	for _, env := range targets {
		if _, ok := counts[env.MachineId]; !ok {
			continue
		}
		if err := o.setHerReflectionWatermark(context.Background(), env.MachineId, now, counts[env.MachineId]); err != nil {
			updated = false
			run.emit(&localv1.HerReflectionEvent{Kind: "progress", Text: "watermark not updated on " + env.MachineName + ": " + err.Error()})
		}
	}
	run.lastReport = report
	run.emit(&localv1.HerReflectionEvent{Kind: "report", ReportMarkdown: report, Text: report, WatermarkUpdated: updated})

	// 报告出来后仍可跟进：同一 run 上继续只读追问。--no-save 不能 --resume，把上一份报告带进提示。
	for {
		select {
		case <-ctx.Done():
			run.emit(&localv1.HerReflectionEvent{Kind: "done", Text: "stopped"})
			return
		case text := <-run.follow:
			run.emit(&localv1.HerReflectionEvent{Kind: "progress", Text: "Follow-up"})
			follow := herreflect.FollowUpPrefix + text
			if prev := strings.TrimSpace(run.lastReport); prev != "" {
				follow += "\n\nPrevious report:\n" + prev
			}
			next, err := o.runReflectionAgent(ctx, run, corpusDir, follow, scans)
			if err != nil {
				run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: err.Error()})
				return
			}
			report = next
			run.lastReport = report
			run.emit(&localv1.HerReflectionEvent{Kind: "report", ReportMarkdown: report, Text: report, WatermarkUpdated: updated})
		}
	}
}

func scanFromProto(env *localv1.HerReflectionEnvironment, got *machinev1.ScanHerSessionsResponse) herreflect.EnvScan {
	out := herreflect.EnvScan{
		MachineID: env.MachineId,
		Name:      env.MachineName,
		Result: herreflect.Result{
			HerHome:      got.HerHome,
			ScannedFiles: int(got.ScannedFiles),
			Truncated:    got.Truncated,
		},
	}
	for _, s := range got.Sessions {
		item := herreflect.Session{
			ID: s.Id, Path: s.Path, Title: s.Title, Cwd: s.Cwd, Bot: s.Bot,
			MessageCount: int(s.MessageCount), ToolFailures: int(s.ToolFailures), Approvals: int(s.Approvals), Excerpt: s.Excerpt,
		}
		if s.StartedAt != nil {
			item.StartedAt = s.StartedAt.AsTime()
		}
		if s.UpdatedAt != nil {
			item.UpdatedAt = s.UpdatedAt.AsTime()
		}
		out.Result.Sessions = append(out.Result.Sessions, item)
	}
	return out
}

func (o *Owner) runReflectionAgent(ctx context.Context, run *reflectionRun, corpus, prompt string, scans []herreflect.EnvScan) (string, error) {
	if os.Getenv("HERMESH_REFLECTION_DEMO") == "1" {
		return o.runDemoReflection(ctx, run, scans, prompt)
	}
	bin := o.herBin()
	if bin == "" {
		return "", errors.New("Her is not installed on this computer; turn Her on, or set HERMESH_REFLECTION_DEMO=1 for a local dry run")
	}
	run.emit(&localv1.HerReflectionEvent{Kind: "progress", Text: "Starting Her reflection agent"})
	cmd, stdout, err := herhost.StartReflectExec(ctx, bin, corpus, run.isolatedHome, prompt+"\n\nRead CORPUS.md in the current directory.")
	if err != nil {
		return "", err
	}
	var lastText strings.Builder
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		note, ok := herreflect.ParseStreamLine(sc.Bytes())
		if !ok {
			continue
		}
		if note.SessionID != "" {
			run.sessionID = note.SessionID
		}
		switch note.Kind {
		case "thinking":
			run.emit(&localv1.HerReflectionEvent{Kind: "thinking", Text: note.Text})
		case "text":
			lastText.WriteString(note.Text)
			run.emit(&localv1.HerReflectionEvent{Kind: "text", Text: note.Text})
		case "tool":
			run.emit(&localv1.HerReflectionEvent{Kind: "tool", ToolName: note.ToolName, ToolStatus: note.ToolStatus, Text: note.Text})
		case "error":
			run.emit(&localv1.HerReflectionEvent{Kind: "error", Text: note.Text})
		}
		if note.Report != "" {
			lastText.Reset()
			lastText.WriteString(note.Report)
		}
	}
	waitErr := cmd.Wait()
	report := strings.TrimSpace(lastText.String())
	if report == "" && waitErr != nil {
		return "", waitErr
	}
	if report == "" {
		report = "# Her harness reflection\n\nThe agent finished without a report.\n"
	}
	return report, nil
}

func (o *Owner) herBin() string {
	if l := o.local(); l != nil {
		if bin := l.HerBin(); bin != "" {
			return bin
		}
	}
	if p, err := exec.LookPath("her"); err == nil {
		return p
	}
	return ""
}

func (o *Owner) runDemoReflection(ctx context.Context, run *reflectionRun, scans []herreflect.EnvScan, prompt string) (string, error) {
	steps := []struct {
		kind, text, tool, status string
		wait                     time.Duration
	}{
		{"thinking", "Reviewing scanned sessions for repeated tool failures and approval friction.", "", "", 200 * time.Millisecond},
		{"tool", "CORPUS.md", "read", "running", 150 * time.Millisecond},
		{"tool", "CORPUS.md", "read", "done", 80 * time.Millisecond},
		{"finding", "Tool failures and approval waits show up across the scanned sessions.", "", "", 120 * time.Millisecond},
	}
	for _, s := range steps {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.wait):
		}
		run.emit(&localv1.HerReflectionEvent{Kind: s.kind, Text: s.text, ToolName: s.tool, ToolStatus: s.status})
	}
	return demoReport(scans, prompt), nil
}

func demoReport(scans []herreflect.EnvScan, prompt string) string {
	var b strings.Builder
	b.WriteString("# Her harness reflection\n\n")
	b.WriteString("## Scan scope summary\n\n")
	total := 0
	fails := 0
	approvals := 0
	for _, env := range scans {
		total += len(env.Result.Sessions)
		fmt.Fprintf(&b, "- **%s**: %d sessions in range (%d files seen)\n", env.Name, len(env.Result.Sessions), env.Result.ScannedFiles)
		for _, s := range env.Result.Sessions {
			fails += s.ToolFailures
			approvals += s.Approvals
		}
	}
	fmt.Fprintf(&b, "\nTotal sessions: %d. Tool-failure signals: %d. Approval signals: %d.\n\n", total, fails, approvals)
	b.WriteString("## Recurring patterns and friction\n\n")
	n := 0
	for _, env := range scans {
		for _, s := range env.Result.Sessions {
			if s.ToolFailures == 0 && s.Approvals == 0 {
				continue
			}
			n++
			fmt.Fprintf(&b, "- `%s` on %s: %d tool-failure signals, %d approval signals. Evidence: %s\n", s.Title, env.Name, s.ToolFailures, s.Approvals, s.ID)
			if n >= 8 {
				break
			}
		}
	}
	if n == 0 {
		b.WriteString("- No strong failure or approval signals in this window; still review long sessions for repeated retries.\n")
	}
	b.WriteString("\n## Prioritized harness improvement suggestions\n\n")
	b.WriteString("1. **Surface tool-failure clusters**\n\n")
	b.WriteString("   Repeated failures should stop after two identical errors so the owner can tighten a skill or connector.\n\n")
	b.WriteString("   - Keep the tool name, error, and session id\n")
	b.WriteString("   - Do not retry the same command blindly\n\n")
	b.WriteString("   ```\n   When a tool fails twice with the same error, stop retrying and report the error, the tool name, and the session id.\n   ```\n\n")
	b.WriteString("2. **Reduce approval friction**\n\n")
	b.WriteString("   Read-only tools currently ask too often. Prefer allowing `read` without a prompt.\n\n")
	b.WriteString("3. **Compare environments**\n\n")
	b.WriteString("   A failure that appears on only one machine is likely local setup, not harness design.\n\n")
	b.WriteString("   > Advice only. The owner decides what to implement.\n\n")
	b.WriteString("## Copyable prompt snippets\n\n")
	b.WriteString("```\nWhen a tool fails twice with the same error, stop retrying and report the error, the tool name, and the session id.\n```\n\n")
	if strings.Contains(prompt, "Owner instructions:") || strings.Contains(prompt, "follow-up") {
		b.WriteString("Follow-up notes were applied to this report. The agent stayed read-only.\n")
	}
	b.WriteString("\nThis report is advice only. No code or harness files were changed.\n")
	return b.String()
}

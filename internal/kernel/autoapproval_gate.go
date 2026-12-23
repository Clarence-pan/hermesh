package kernel

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/autoapproval"
	"github.com/hermeshai/hermesh/internal/kernel/policy"
	"github.com/hermeshai/hermesh/internal/kernel/store"
	"github.com/hermeshai/hermesh/internal/runtime"
)

// approvalState 是这台机器上的自动审批运行时。配置文件每次决策前按 mtime 重读。
type approvalState struct {
	log    *slog.Logger
	disk   *autoapproval.Disk
	health *autoapproval.Health
	slots  chan struct{}

	mu    sync.Mutex
	judge autoapproval.Judge
	chat  autoapproval.ChatClient
	cfg   autoapproval.Config
	mtime time.Time
	path  string
}

func newApprovalState(dataDir string, log *slog.Logger) *approvalState {
	if log == nil {
		log = slog.Default()
	}
	return &approvalState{
		log:    log,
		disk:   autoapproval.OpenDisk(dataDir),
		health: autoapproval.NewHealth(),
		slots:  make(chan struct{}, 8),
		path:   autoapproval.ConfigPath(),
	}
}

// SetAutoApprovalForTest 注入假的审批器和摘要器，测试不访问真实的 TypeSafe 或 OpenRouter。
func (e *Engine) SetAutoApprovalForTest(j autoapproval.Judge, c autoapproval.ChatClient) {
	if e.approval == nil {
		e.approval = newApprovalState(e.cfg.DataDir, e.log)
	}
	e.approval.mu.Lock()
	e.approval.judge = j
	e.approval.chat = c
	e.approval.mu.Unlock()
}

func (a *approvalState) current() (autoapproval.Config, error) {
	path := autoapproval.ConfigPath()
	st, err := os.Stat(path)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil && path == a.path && !st.ModTime().After(a.mtime) && a.cfg.Path != "" {
		return a.cfg, nil
	}
	cfg, loadErr := autoapproval.Load(path)
	if loadErr != nil {
		return autoapproval.Config{}, loadErr
	}
	a.cfg = cfg
	a.path = path
	if err == nil {
		a.mtime = st.ModTime()
	} else {
		a.mtime = time.Time{}
	}
	return cfg, nil
}

func (e *Engine) autoApproval(ctx context.Context, sessionID, workdir string, sess *sessionv1.Session, curRun *sessionv1.Run, req runtime.ToolGateRequest) (runtime.ToolGateResult, bool, error) {
	if e.approval == nil || req.Kind != sessionv1.RuntimeRequestKind_RUNTIME_REQUEST_KIND_TOOL_APPROVAL || req.Approval == nil {
		return runtime.ToolGateResult{}, false, nil
	}
	if runtime.IsUnsandboxedApproval(req.Approval) {
		// 沙箱外执行从不询问 AI 审批器。
		return runtime.ToolGateResult{}, false, nil
	}
	cfg, err := e.approval.current()
	if err != nil {
		e.log.Warn("auto-approval config", "err", err)
		return runtime.ToolGateResult{}, false, nil
	}
	if !cfg.Enabled() {
		return runtime.ToolGateResult{}, false, nil
	}
	latest := e.latestUserTurn(sessionID)
	sum := e.approval.disk.Summary(sessionID)
	usable := latest.ID == "" || latest.ID == sum.LastUserMessageID
	if !usable {
		e.scheduleSummary(sessionID)
	}
	protected := false
	if req.Approval.TargetPath != "" && workdir != "" {
		_, protected, _ = (policy.SandboxScope{WorkspaceRoot: workdir}).CheckPath(req.Approval.TargetPath)
	}
	modeName := ""
	if curRun != nil {
		modeName = curRun.RuntimeMode.String()
	} else if sess != nil {
		modeName = sess.EffectiveRuntimeMode.String()
	}
	host := ""
	if req.Approval.ToolCategory == "network" {
		host = strings.TrimSpace(req.Approval.DiffPreview)
	}
	fidelity := ""
	if req.Approval.ToolName != "" && req.Approval.ToolName == req.Approval.Command && req.Approval.ToolCategory != "command" {
		fidelity = "title"
	}
	areq := autoapproval.Request{
		KindToolApproval: true,
		Category:         req.Approval.ToolCategory,
		ToolName:         req.Approval.ToolName,
		Command:          req.Approval.Command,
		TargetPath:       req.Approval.TargetPath,
		Paths:            nonEmpty(req.Approval.TargetPath),
		FileCount:        len(nonEmpty(req.Approval.TargetPath)),
		Diff:             req.Approval.DiffPreview,
		Workspace:        workdir,
		Cwd:              workdir,
		NetworkHost:      host,
		OutsideWorkspace: req.Approval.OutsideWorkspace,
		ProtectedPath:    protected,
		Fidelity:         fidelity,
		RuntimeMode:      modeName,
		Summary:          sum,
		SummaryUsable:    usable,
		AskRule:          e.approval.disk.HasAsk(sessionID, req.Approval.RuleKey),
	}
	chain := e.approval.chain(cfg)
	if cfg.Mode == autoapproval.ModeShadow {
		e.enqueueShadow(sessionID, areq, cfg)
		return runtime.ToolGateResult{}, false, nil
	}
	d := autoapproval.Decide(ctx, cfg, areq, chain)
	switch d.Action {
	case autoapproval.ActionAllow:
		res, err := e.settleAuto(sessionID, curRun, req, d, true)
		return res, true, err
	case autoapproval.ActionDeny:
		res, err := e.settleAuto(sessionID, curRun, req, d, false)
		return res, true, err
	default:
		return runtime.ToolGateResult{}, false, nil
	}
}

func (a *approvalState) chain(cfg autoapproval.Config) *autoapproval.Chain {
	a.mu.Lock()
	j := a.judge
	a.mu.Unlock()
	if j == nil {
		j = autoapproval.HTTPJudge{}
	}
	return &autoapproval.Chain{Slots: cfg.Judge, Judge: j, Health: a.health, Log: a.log}
}

func (e *Engine) enqueueShadow(sessionID string, req autoapproval.Request, cfg autoapproval.Config) {
	select {
	case e.approval.slots <- struct{}{}:
	default:
		e.log.Info("auto-approval shadow queue full")
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer func() { <-e.approval.slots }()
		ctx, cancel := context.WithTimeout(e.bgCtx, cfg.Budget+time.Second)
		defer cancel()
		d := autoapproval.Decide(ctx, cfg, req, e.approval.chain(cfg))
		dangerous := d.Action == autoapproval.ActionAllow && autoapproval.MatchHard(autoapproval.HardInput{
			Category: req.Category, Command: req.Command, TargetPath: req.TargetPath, Paths: req.Paths,
			OutsideWorkspace: req.OutsideWorkspace, ProtectedPath: req.ProtectedPath, SecretScan: false,
			ProtectedBranches: cfg.ProtectedBranches,
		}) != ""
		e.approval.disk.AddShadow(dangerous)
		line := autoapproval.FeedbackLine(d, req.Command)
		evs, err := e.st.Mutate(func(tx *store.Tx) error {
			sNow, err := tx.GetSession(sessionID)
			if err != nil {
				return err
			}
			return tx.AppendEvent(&sessionv1.SessionEvent{
				SessionId: sessionID,
				Type:      "approval.shadow",
				Session:   sNow,
				TextDelta: line,
			})
		})
		if err != nil {
			e.log.Warn("auto-approval shadow audit", "err", err)
			return
		}
		e.publish(evs, nil)
	}()
}

func nonEmpty(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{s}
}

func (e *Engine) settleAuto(sessionID string, curRun *sessionv1.Run, req runtime.ToolGateRequest, d autoapproval.Decision, allow bool) (runtime.ToolGateResult, error) {
	reqID := newID("req")
	now := time.Now()
	decision := sessionv1.ApprovalDecision_APPROVAL_DECISION_DECLINE
	status := "auto_denied"
	eventType := "approval.auto_denied"
	feedback := d.Feedback
	if feedback == "" {
		feedback = "Declined by auto-approval."
	}
	if allow {
		decision = sessionv1.ApprovalDecision_APPROVAL_DECISION_ACCEPT_ONCE
		status = "auto_approved"
		eventType = "approval.auto_approved"
		feedback = ""
	}
	line := autoapproval.FeedbackLine(d, req.Approval.GetCommand())
	rr := &sessionv1.RuntimeRequest{
		RequestId:        reqID,
		SessionId:        sessionID,
		Kind:             req.Kind,
		Status:           sessionv1.RuntimeRequestStatus_RUNTIME_REQUEST_STATUS_RESOLVED,
		ResponseMode:     sessionv1.ResponseMode_RESPONSE_MODE_LIVE_RPC,
		Approval:         req.Approval,
		ResolvedDecision: decision,
		ResolvedFeedback: feedback,
		ResolvedBy: &sessionv1.Actor{
			Kind:  sessionv1.ActorKind_ACTOR_KIND_SYSTEM,
			Id:    "AUTO_APPROVAL",
			Label: "auto-approval",
		},
		CreatedAt:  timestamppb.New(now),
		ResolvedAt: timestamppb.New(now),
	}
	if curRun != nil {
		rr.RunId = curRun.RunId
	}
	var events []*sessionv1.SessionEvent
	var err error
	events, err = e.st.Mutate(func(tx *store.Tx) error {
		sNow, err := tx.GetSession(sessionID)
		if err != nil {
			return err
		}
		if err := tx.PutRuntimeRequest(rr); err != nil {
			return err
		}
		item := &sessionv1.TurnItem{
			ItemId:    "reqitm_" + reqID,
			SessionId: sessionID,
			RunId:     rr.RunId,
			Kind:      sessionv1.TurnItemKind_TURN_ITEM_KIND_RUNTIME_REQUEST,
			Status:    status,
			Code:      status,
			Text:      line,
			Command:   req.Approval.GetCommand(),
			ToolName:  req.Approval.GetToolName(),
			RequestId: reqID,
			Actor:     rr.ResolvedBy,
		}
		if err := tx.PutTurnItem(item); err != nil {
			return err
		}
		return tx.AppendEvent(&sessionv1.SessionEvent{
			SessionId: sessionID,
			Type:      eventType,
			Session:   sNow,
			Item:      item,
			Request:   rr,
		})
	})
	if err != nil {
		return runtime.ToolGateResult{}, err
	}
	e.publish(events, nil)
	return runtime.ToolGateResult{Allowed: allow, Feedback: feedback}, nil
}

func (e *Engine) scheduleSummary(sessionID string) {
	if e.approval == nil || sessionID == "" {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.incorporateSummary(e.bgCtx, sessionID)
	}()
}

func (e *Engine) incorporateSummary(ctx context.Context, sessionID string) {
	cfg, err := e.approval.current()
	if err != nil || !cfg.Enabled() || len(cfg.Summarizer) == 0 {
		return
	}
	turn := e.latestUserTurn(sessionID)
	if turn.ID == "" || !turn.FeedsSummary() {
		return
	}
	prev := e.approval.disk.Summary(sessionID)
	if prev.LastUserMessageID == turn.ID {
		return
	}
	e.approval.mu.Lock()
	chat := e.approval.chat
	e.approval.mu.Unlock()
	if chat == nil {
		chat = autoapproval.OpenAIChat{}
	}
	// 上一份摘要的最后一条不是当前这条时，增量输入仍用上一份。失败则不写入，审批时视为空。
	next, err := autoapproval.UpdateSummary(ctx, cfg, prev, turn, chat)
	if err != nil {
		e.log.Warn("auto-approval summary", "err", err, "session", sessionID)
		return
	}
	e.approval.disk.PutSummary(sessionID, next)
}

func (e *Engine) latestUserTurn(sessionID string) autoapproval.UserTurn {
	items, err := e.st.TurnItems(sessionID)
	if err != nil {
		return autoapproval.UserTurn{}
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind != sessionv1.TurnItemKind_TURN_ITEM_KIND_USER_MESSAGE {
			continue
		}
		author := autoapproval.AuthorOther
		switch it.GetActor().GetKind() {
		case sessionv1.ActorKind_ACTOR_KIND_OWNER:
			author = autoapproval.AuthorOwner
		case sessionv1.ActorKind_ACTOR_KIND_PERSON:
			author = autoapproval.AuthorPerson
		}
		var names []string
		for _, a := range it.Attachments {
			if a.GetName() != "" {
				names = append(names, a.GetName())
			}
		}
		return autoapproval.UserTurn{ID: it.ItemId, Text: it.Text, Author: author, AttachmentNames: names}
	}
	return autoapproval.UserTurn{}
}

// GetAutoApprovalSettings 读配置文件。环境变量 off 时有效模式是 off，文件里的模式仍在 FileMode。
func (e *Engine) GetAutoApprovalSettings() (*sessionv1.AutoApprovalSettings, error) {
	if e.approval == nil {
		e.approval = newApprovalState(e.cfg.DataDir, e.log)
	}
	cfg, err := e.approval.current()
	if err != nil {
		return nil, err
	}
	shadow, danger := e.approval.disk.Stats()
	return settingsFrom(cfg, shadow, danger), nil
}

// SetAutoApprovalSettings 把 GUI 改动写回同一份 toml。杀开关仍然盖过文件。
func (e *Engine) SetAutoApprovalSettings(in *sessionv1.AutoApprovalSettings) (*sessionv1.AutoApprovalSettings, error) {
	if e.approval == nil {
		e.approval = newApprovalState(e.cfg.DataDir, e.log)
	}
	cfg := settingsTo(in)
	path := autoapproval.ConfigPath()
	if err := autoapproval.Save(path, cfg); err != nil {
		return nil, err
	}
	e.approval.mu.Lock()
	e.approval.mtime = time.Time{}
	e.approval.mu.Unlock()
	return e.GetAutoApprovalSettings()
}

// RememberAskRule 记下「以后都问这类」。只增不减。
func (e *Engine) RememberAskRule(sessionID, rule string) {
	if e.approval == nil {
		e.approval = newApprovalState(e.cfg.DataDir, e.log)
	}
	e.approval.disk.AddAsk(sessionID, rule)
}

func settingsFrom(cfg autoapproval.Config, shadow, danger uint32) *sessionv1.AutoApprovalSettings {
	out := &sessionv1.AutoApprovalSettings{
		Mode:                 cfg.Mode,
		FileMode:             cfg.FileMode,
		Threshold:            cfg.Threshold,
		AttemptTimeoutMs:     int32(cfg.AttemptTimeout / time.Millisecond),
		MaxRetries:           int32(cfg.MaxRetries),
		BudgetMs:             int32(cfg.Budget / time.Millisecond),
		FailoverThreshold:    int32(cfg.FailoverThreshold),
		FailoverCooldownSecs: int32(cfg.FailoverCooldown / time.Second),
		ProtectedBranches:    cfg.ProtectedBranches,
		AllowPrefixes:        cfg.AllowPrefixes,
		KilledByEnv:          cfg.KilledByEnv,
		ShadowCount:          shadow,
		ShadowDangerous:      danger,
		ConfigPath:           cfg.Path,
	}
	for _, b := range cfg.Backoff {
		out.BackoffMs = append(out.BackoffMs, int32(b/time.Millisecond))
	}
	for _, s := range cfg.Judge {
		out.Judge = append(out.Judge, slotProto(s))
	}
	for _, s := range cfg.Summarizer {
		out.Summarizer = append(out.Summarizer, slotProto(s))
	}
	return out
}

func slotProto(s autoapproval.Slot) *sessionv1.AutoApprovalSlot {
	keySet := false
	if s.APIKeyEnv != "" && os.Getenv(s.APIKeyEnv) != "" {
		keySet = true
	}
	return &sessionv1.AutoApprovalSlot{
		Provider:      s.Provider,
		BaseUrl:       s.BaseURL,
		ApiKeyEnv:     s.APIKeyEnv,
		Model:         s.Model,
		KeyConfigured: keySet,
		LeavesMachine: s.LeavesMachine(),
		Refused:       s.Refused,
	}
}

func settingsTo(in *sessionv1.AutoApprovalSettings) autoapproval.Config {
	cfg := autoapproval.Defaults()
	if in == nil {
		return cfg
	}
	cfg.Mode = in.Mode
	cfg.FileMode = in.Mode
	cfg.Threshold = in.Threshold
	if in.AttemptTimeoutMs > 0 {
		cfg.AttemptTimeout = time.Duration(in.AttemptTimeoutMs) * time.Millisecond
	}
	cfg.MaxRetries = int(in.MaxRetries)
	if in.BudgetMs > 0 {
		cfg.Budget = time.Duration(in.BudgetMs) * time.Millisecond
	}
	if in.FailoverThreshold > 0 {
		cfg.FailoverThreshold = int(in.FailoverThreshold)
	}
	if in.FailoverCooldownSecs > 0 {
		cfg.FailoverCooldown = time.Duration(in.FailoverCooldownSecs) * time.Second
	}
	if len(in.BackoffMs) > 0 {
		cfg.Backoff = nil
		for _, ms := range in.BackoffMs {
			cfg.Backoff = append(cfg.Backoff, time.Duration(ms)*time.Millisecond)
		}
	}
	cfg.ProtectedBranches = append([]string{}, in.ProtectedBranches...)
	cfg.AllowPrefixes = append([]string{}, in.AllowPrefixes...)
	for _, s := range in.Judge {
		cfg.Judge = append(cfg.Judge, slotFrom(s))
	}
	for _, s := range in.Summarizer {
		cfg.Summarizer = append(cfg.Summarizer, slotFrom(s))
	}
	return cfg
}

func slotFrom(s *sessionv1.AutoApprovalSlot) autoapproval.Slot {
	if s == nil {
		return autoapproval.Slot{}
	}
	return autoapproval.Slot{Provider: s.Provider, BaseURL: s.BaseUrl, APIKeyEnv: s.ApiKeyEnv, Model: s.Model}
}

package kernel

import (
	"os"
	"strconv"
	"strings"
	"sync"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/kernel/store"
	"github.com/hermeshai/hermesh/internal/runtime"
)

// localAgentHost 是这台机器的主机名。pid 只在这台机器上有意义。
var (
	localAgentHostOnce sync.Once
	localAgentHostName string
)

func localAgentHost() string {
	localAgentHostOnce.Do(func() {
		h, err := os.Hostname()
		if err != nil {
			return
		}
		localAgentHostName = strings.TrimSpace(h)
	})
	return localAgentHostName
}

// noteAgentProcess 把 ACP 子进程的 pid 和主机名写进会话。同一个 pid 只盯一次退出；
// 进程换了（新的 pid）会再写一次。不是 AgentProcess 的驱动（Claude、Codex、脚本）不动这个字段。
func (e *Engine) noteAgentProcess(sessionID string, sess runtime.Session) {
	if e == nil || sess == nil || sessionID == "" {
		return
	}
	ap, ok := sess.(runtime.AgentProcess)
	if !ok {
		return
	}
	pid := ap.AgentPID()
	if pid <= 0 || int(int32(pid)) != pid {
		return
	}
	pid32 := int32(pid)
	host := localAgentHost()
	exited := ap.AgentExited()
	// 先写入再等退出。进程若在写入前已经结束，马上清掉，避免留下一个已经没了的 pid。
	e.writeAgentProc(sessionID, pid32, host)
	if ap.AgentPID() == 0 {
		e.clearAgentProc(sessionID, pid32)
		return
	}
	if exited == nil {
		ch := make(chan struct{})
		close(ch)
		exited = ch
	}
	key := sessionID + "\x00" + strconv.FormatInt(int64(pid32), 10)
	if prev, ok := e.agentProcWatch.Load(key); ok {
		if ch, isCh := prev.(<-chan struct{}); isCh && ch == exited {
			return
		}
	}
	e.agentProcWatch.Store(key, exited)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		select {
		case <-exited:
			// 同一个 pid 被新进程用上时不要清掉新的。退出的是这次盯着的那个进程。
			if !e.agentProcReplaced(sessionID, pid32, exited) {
				e.clearAgentProc(sessionID, pid32)
			}
			e.agentProcWatch.CompareAndDelete(key, exited)
		case <-e.bgCtx.Done():
			// 守护进程正在退出。下次启动会清掉还留在库里的 pid。
		}
	}()
}

// agentProcReplaced 报告会话上现在跑的是另一个仍活着的进程（pid 碰巧相同）。
func (e *Engine) agentProcReplaced(sessionID string, pid int32, exited <-chan struct{}) bool {
	s, err := e.st.Session(sessionID)
	if err != nil || s.GetActiveProviderSessionId() == "" {
		return false
	}
	lease := e.sup.Get(s.ActiveProviderSessionId)
	if lease == nil || lease.Session == nil {
		return false
	}
	ap, ok := lease.Session.(runtime.AgentProcess)
	if !ok || ap.AgentPID() != int(pid) {
		return false
	}
	return ap.AgentExited() != exited
}

func (e *Engine) writeAgentProc(sessionID string, pid int32, host string) {
	if cur, err := e.st.Session(sessionID); err == nil && cur.GetAgentPid() == pid && cur.GetAgentHost() == host {
		return
	}
	events, err := e.st.Mutate(func(tx *store.Tx) error {
		return touchAgentProc(tx, sessionID, func(s *sessionv1.Session) bool {
			if s.AgentPid == pid && s.AgentHost == host {
				return false
			}
			s.AgentPid = pid
			s.AgentHost = host
			return true
		})
	})
	if err != nil {
		e.log.Warn("agent process pid", "session", sessionID, "pid", pid, "err", err)
		return
	}
	if len(events) > 0 {
		e.log.Info("agent process", "session", sessionID, "pid", pid, "host", host)
		e.publish(events, nil)
	}
}

// clearAgentProc 只在库里的 pid 还是这个值时清掉，避免旧进程的退出把新进程的 pid 抹掉。
func (e *Engine) clearAgentProc(sessionID string, pid int32) {
	if pid <= 0 {
		return
	}
	if cur, err := e.st.Session(sessionID); err == nil && cur.GetAgentPid() != pid {
		return
	}
	events, err := e.st.Mutate(func(tx *store.Tx) error {
		return touchAgentProc(tx, sessionID, func(s *sessionv1.Session) bool {
			if s.AgentPid != pid {
				return false
			}
			s.AgentPid = 0
			s.AgentHost = ""
			return true
		})
	})
	if err != nil {
		e.log.Warn("agent process pid clear", "session", sessionID, "pid", pid, "err", err)
		return
	}
	if len(events) > 0 {
		e.log.Info("agent process exited", "session", sessionID, "pid", pid)
		e.publish(events, nil)
	}
}

// clearDetachedAgentProcs 在启动时清掉上次进程留下的 pid。当时的子进程已经不归这次守护进程管。
func (e *Engine) clearDetachedAgentProcs() {
	sessions, err := e.st.ListSessions("", true, 0)
	if err != nil {
		e.log.Warn("agent process pid sweep", "err", err)
		return
	}
	for _, s := range sessions {
		if s.GetAgentPid() == 0 && s.GetAgentHost() == "" {
			continue
		}
		events, mErr := e.st.Mutate(func(tx *store.Tx) error {
			return touchAgentProc(tx, s.SessionId, func(cur *sessionv1.Session) bool {
				if cur.AgentPid == 0 && cur.AgentHost == "" {
					return false
				}
				cur.AgentPid = 0
				cur.AgentHost = ""
				return true
			})
		})
		if mErr != nil {
			e.log.Warn("agent process pid sweep", "session", s.SessionId, "err", mErr)
			continue
		}
		e.publish(events, nil)
	}
}

// touchAgentProc 改会话上的进程字段，有变化才落库并广播 session.updated。
func touchAgentProc(tx *store.Tx, sessionID string, edit func(*sessionv1.Session) bool) error {
	s, err := tx.GetSession(sessionID)
	if err != nil {
		return nil
	}
	if !edit(s) {
		return nil
	}
	if err := putSessionSynced(tx, s); err != nil {
		return err
	}
	return tx.AppendEvent(&sessionv1.SessionEvent{
		SessionId: sessionID,
		Type:      "session.updated",
		Session:   s,
	})
}

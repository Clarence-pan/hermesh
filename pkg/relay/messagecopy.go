package relay

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	relayv1 "github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1"
	"github.com/hermeshai/hermesh/pkg/identity"
)

// 消息抄送用独立的表，不占用 delta 邮箱。每个 owner 有自己的单调 seq。
// 正文只存一份密文；状态事件是 relay 的元数据，和 MessageService.Status 同一信任级别。
// 在线 deliverDirect 不经过这里，因此没有抄送，也没有状态事件。

const (
	// MessageCopyRetention 与收件消息的保留期对齐。
	MessageCopyRetention = 30 * 24 * time.Hour
	maxMessageCopies     = 5000
	maxMessageCopyBytes  = 64 << 20
	maxCopyEnvelope      = 1 << 20
	copyPullDefault      = 64
	copyPullMax          = 256
	// watchEventBatch 是 WatchOwner 单次附带的状态事件条数。更多则让设备自己拉。
	watchEventBatch = 32
)

// ErrCopySummary 表示配额已经被仍在处理（waiting/taken）的副本占满。
// 调用方应改发摘要副本，不能把还在排队的任务挤掉。
var ErrCopySummary = errors.New("message_copy_summary_only")

// Copy is one stored envelope. Envelope and Credential are marshaled Signed blobs.
type Copy struct {
	Seq         uint64
	MessageID   string
	SenderID    string
	TargetInbox string
	SenderKind  string
	Envelope    []byte
	Credential  []byte
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// StateEvent is one relay-generated state transition.
type StateEvent struct {
	Seq       uint64
	MessageID string
	Inbox     string
	State     string
	At        time.Time
}

// MessageCopyStore is the zero-knowledge mailbox for task copies and the
// state log beside it. Seq is per owner, not a cross-owner autoincrement.
type MessageCopyStore interface {
	AppendCopy(ownerID string, c Copy) (seq uint64, existed bool, err error)
	PullCopies(ownerID string, after uint64, limit int, now time.Time) (copies []Copy, hasMore bool, head uint64, err error)
	CopyHead(ownerID string, now time.Time) (uint64, error)
	AppendEvents(ownerID, inbox string, ids []string, state string, at time.Time) error
	PullEvents(ownerID string, after uint64, limit int, now time.Time) (events []StateEvent, hasMore bool, head uint64, err error)
	EventHead(ownerID string, now time.Time) (uint64, error)
	// EventsAfter is a short page for WatchOwner. reset is true when the
	// caller must pull: the gap is larger than limit.
	EventsAfter(ownerID string, after uint64, limit int, now time.Time) (events []StateEvent, head uint64, reset bool, err error)
	PurgeCopies(now time.Time) error
}

func (s *Server) copyStore() MessageCopyStore {
	if cs, ok := s.store.(MessageCopyStore); ok {
		return cs
	}
	return &s.messageMem
}

func (s *Server) noteMessageStates(t *tenant, inbox string, ids []string, state string, at time.Time) {
	if t == nil || len(ids) == 0 {
		return
	}
	if err := s.copyStore().AppendEvents(t.ownerID, inbox, ids, state, at); err != nil {
		s.log.Warn("recording message state", "owner", t.ownerID, "state", state, "err", err)
		return
	}
	s.wakeOwner(t)
}

func (s *Server) noteMessageRefs(refs []MessageRef, state string, at time.Time) {
	type key struct{ owner, inbox string }
	grouped := map[key][]string{}
	var owners []string
	seen := map[string]bool{}
	for _, r := range refs {
		grouped[key{r.OwnerID, r.Inbox}] = append(grouped[key{r.OwnerID, r.Inbox}], r.ID)
		if !seen[r.OwnerID] {
			seen[r.OwnerID] = true
			owners = append(owners, r.OwnerID)
		}
	}
	for k, ids := range grouped {
		if err := s.copyStore().AppendEvents(k.owner, k.inbox, ids, state, at); err != nil {
			s.log.Warn("recording message state", "owner", k.owner, "state", state, "err", err)
		}
	}
	for _, owner := range owners {
		s.wakeOwnerID(owner)
	}
}

func (m *messageService) AppendMessageCopy(ctx context.Context, req *relayv1.AppendMessageCopyRequest) (*relayv1.AppendMessageCopyResponse, error) {
	p := peerFrom(ctx)
	if p == nil || p.subject == nil || p.subject.PublicKey == nil {
		return nil, errf(connect.CodeUnauthenticated, "no sender")
	}
	env := &identityv1.MessageCopyEnvelope{}
	if err := identity.VerifyWith(req.GetEnvelope(), p.subject.PublicKey, env); err != nil {
		return nil, errf(connect.CodeInvalidArgument, "message copy signature: "+err.Error())
	}
	if env.OwnerId != p.t.ownerID || env.SenderId != p.subject.ID || env.MessageId == "" || env.TargetInbox == "" {
		return nil, errf(connect.CodeInvalidArgument, "message copy is not this sender's")
	}
	if err := m.checkCopyCredential(p, env, req.GetSenderCredential()); err != nil {
		return nil, err
	}
	rec, ok, err := m.s.messageStore().LookupMessage(p.t.ownerID, env.MessageId)
	if err != nil {
		return nil, err
	}
	// 同一 owner 下的其他客户端不能给别人的 message_id 补一份抄送。
	if !ok || rec.SenderID != p.subject.ID || rec.Inbox != env.TargetInbox {
		return nil, errf(connect.CodePermissionDenied, "message copy does not match the message this sender queued")
	}
	rawEnv, err := proto.Marshal(req.GetEnvelope())
	if err != nil {
		return nil, err
	}
	rawCred, err := proto.Marshal(req.GetSenderCredential())
	if err != nil {
		return nil, err
	}
	if len(rawEnv)+len(rawCred) > maxCopyEnvelope {
		return nil, errf(connect.CodeInvalidArgument, "message copy envelope too large")
	}
	ttl := MessageCopyRetention
	if req.GetTtlSeconds() > 0 {
		ttl = min(time.Duration(req.GetTtlSeconds())*time.Second, MessageCopyRetention)
	}
	now := time.Now()
	seq, _, err := m.s.copyStore().AppendCopy(p.t.ownerID, Copy{
		MessageID: env.MessageId, SenderID: env.SenderId, TargetInbox: env.TargetInbox, SenderKind: env.SenderKind,
		Envelope: rawEnv, Credential: rawCred, CreatedAt: now, ExpiresAt: now.Add(ttl),
	})
	if errors.Is(err, ErrCopySummary) {
		return nil, errf(connect.CodeResourceExhausted, ErrCopySummary.Error())
	}
	if err != nil {
		return nil, err
	}
	m.s.wakeOwner(p.t)
	return &relayv1.AppendMessageCopyResponse{Seq: seq}, nil
}

func (m *messageService) checkCopyCredential(p *peer, env *identityv1.MessageCopyEnvelope, cred *identityv1.Signed) error {
	switch p.role {
	case relayv1.Role_ROLE_MACHINE:
		if env.SenderKind != "machine" {
			return errf(connect.CodePermissionDenied, "a machine copy must say machine")
		}
		mc, pub, err := p.t.trust.VerifyMachineCert(cred)
		if err != nil || mc.GetMachineId() != env.SenderId || pub == nil || !pub.Equal(p.subject.PublicKey) {
			return errf(connect.CodePermissionDenied, "message copy machine cert does not match the caller")
		}
	case relayv1.Role_ROLE_CLIENT:
		if env.SenderKind != "client" {
			return errf(connect.CodePermissionDenied, "a client copy must say client")
		}
		g, pub, err := p.t.trust.VerifyGrant(cred, time.Now())
		if err != nil || g.GetClientId() != env.SenderId || pub == nil || !pub.Equal(p.subject.PublicKey) {
			return errf(connect.CodePermissionDenied, "message copy grant does not match the caller")
		}
	default:
		return errf(connect.CodePermissionDenied, "only a machine or client appends a message copy")
	}
	return nil
}

func (o *ownerControl) PullMessageCopies(ctx context.Context, req *relayv1.PullMessageCopiesRequest) (*relayv1.PullMessageCopiesResponse, error) {
	p := peerFrom(ctx)
	limit := copyLimit(req.GetLimit())
	copies, more, head, err := o.s.copyStore().PullCopies(p.t.ownerID, req.GetAfterSeq(), limit, time.Now())
	if err != nil {
		return nil, err
	}
	out := make([]*relayv1.MessageCopyRecord, 0, len(copies))
	for _, c := range copies {
		env, cred := &identityv1.Signed{}, &identityv1.Signed{}
		if proto.Unmarshal(c.Envelope, env) != nil || proto.Unmarshal(c.Credential, cred) != nil {
			continue
		}
		out = append(out, &relayv1.MessageCopyRecord{
			Seq: c.Seq, MessageId: c.MessageID, SenderId: c.SenderID, TargetInbox: c.TargetInbox,
			Envelope: env, SenderCredential: cred, CreatedAt: timestamppb.New(c.CreatedAt), ExpiresAt: timestamppb.New(c.ExpiresAt),
		})
	}
	return &relayv1.PullMessageCopiesResponse{Copies: out, HasMore: more, HeadSeq: head}, nil
}

func (o *ownerControl) PullMessageStateEvents(ctx context.Context, req *relayv1.PullMessageStateEventsRequest) (*relayv1.PullMessageStateEventsResponse, error) {
	p := peerFrom(ctx)
	events, more, head, err := o.s.copyStore().PullEvents(p.t.ownerID, req.GetAfterSeq(), copyLimit(req.GetLimit()), time.Now())
	if err != nil {
		return nil, err
	}
	return &relayv1.PullMessageStateEventsResponse{Events: stateEventsProto(events), HasMore: more, HeadSeq: head}, nil
}

func copyLimit(n uint32) int {
	if n <= 0 {
		return copyPullDefault
	}
	if int(n) > copyPullMax {
		return copyPullMax
	}
	return int(n)
}

func stateEventsProto(events []StateEvent) []*relayv1.MessageStateEvent {
	out := make([]*relayv1.MessageStateEvent, 0, len(events))
	for _, e := range events {
		out = append(out, &relayv1.MessageStateEvent{
			Seq: e.Seq, MessageId: e.MessageID, Inbox: e.Inbox, State: e.State, At: timestamppb.New(e.At),
		})
	}
	return out
}

func messagePending(state string, exists bool) bool {
	return exists && (state == "waiting" || state == "taken")
}

// --- SQLite ---

func (s *Store) nextCCSeq(tx *sql.Tx, owner, kind string) (uint64, error) {
	if _, err := tx.Exec(`INSERT INTO message_cc_seq(owner_id, kind, next_seq) VALUES(?, ?, 0) ON CONFLICT(owner_id, kind) DO NOTHING`, owner, kind); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE message_cc_seq SET next_seq = next_seq + 1 WHERE owner_id = ? AND kind = ?`, owner, kind); err != nil {
		return 0, err
	}
	var seq uint64
	err := tx.QueryRow(`SELECT next_seq FROM message_cc_seq WHERE owner_id = ? AND kind = ?`, owner, kind).Scan(&seq)
	return seq, err
}

func (s *Store) AppendCopy(ownerID string, c Copy) (uint64, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	now := c.CreatedAt
	if now.IsZero() {
		now = time.Now()
	}
	if _, err := tx.Exec(`DELETE FROM message_copies WHERE owner_id = ? AND expires_at <= ?`, ownerID, now.UnixNano()); err != nil {
		return 0, false, err
	}
	var existing uint64
	err = tx.QueryRow(`SELECT seq FROM message_copies WHERE owner_id = ? AND message_id = ?`, ownerID, c.MessageID).Scan(&existing)
	if err == nil {
		return existing, true, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	nbytes := len(c.Envelope) + len(c.Credential)
	for {
		var count, bytes int
		if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(nbytes), 0) FROM message_copies WHERE owner_id = ?`, ownerID).Scan(&count, &bytes); err != nil {
			return 0, false, err
		}
		if count < maxMessageCopies && bytes+nbytes <= maxMessageCopyBytes {
			break
		}
		var seq int64
		// 只淘汰已经终态的最老副本。waiting/taken 继续占着配额。
		err := tx.QueryRow(`SELECT c.seq FROM message_copies c
LEFT JOIN messages m ON m.id = c.message_id
WHERE c.owner_id = ? AND (m.id IS NULL OR m.state NOT IN ('waiting', 'taken'))
ORDER BY c.seq LIMIT 1`, ownerID).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, ErrCopySummary
		}
		if err != nil {
			return 0, false, err
		}
		if _, err := tx.Exec(`DELETE FROM message_copies WHERE owner_id = ? AND seq = ?`, ownerID, seq); err != nil {
			return 0, false, err
		}
	}
	seq, err := s.nextCCSeq(tx, ownerID, "copy")
	if err != nil {
		return 0, false, err
	}
	_, err = tx.Exec(`INSERT INTO message_copies(owner_id, seq, message_id, sender_id, target_inbox, sender_kind, envelope, credential, created_at, expires_at, nbytes)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ownerID, seq, c.MessageID, c.SenderID, c.TargetInbox, c.SenderKind, c.Envelope, c.Credential, now.UnixNano(), c.ExpiresAt.UnixNano(), nbytes)
	if err != nil {
		return 0, false, err
	}
	return seq, false, tx.Commit()
}

func (s *Store) PullCopies(ownerID string, after uint64, limit int, now time.Time) ([]Copy, bool, uint64, error) {
	head, err := s.CopyHead(ownerID, now)
	if err != nil {
		return nil, false, 0, err
	}
	if limit <= 0 {
		limit = copyPullDefault
	}
	rows, err := s.db.Query(`SELECT seq, message_id, sender_id, target_inbox, sender_kind, envelope, credential, created_at, expires_at
FROM message_copies WHERE owner_id = ? AND seq > ? AND expires_at > ? ORDER BY seq LIMIT ?`, ownerID, after, now.UnixNano(), limit+1)
	if err != nil {
		return nil, false, 0, err
	}
	defer rows.Close()
	var out []Copy
	for rows.Next() {
		var c Copy
		var created, expires int64
		if err := rows.Scan(&c.Seq, &c.MessageID, &c.SenderID, &c.TargetInbox, &c.SenderKind, &c.Envelope, &c.Credential, &created, &expires); err != nil {
			return nil, false, 0, err
		}
		c.CreatedAt, c.ExpiresAt = time.Unix(0, created), time.Unix(0, expires)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, 0, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, head, nil
}

func (s *Store) CopyHead(ownerID string, _ time.Time) (uint64, error) {
	var seq uint64
	err := s.db.QueryRow(`SELECT next_seq FROM message_cc_seq WHERE owner_id = ? AND kind = 'copy'`, ownerID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

func (s *Store) AppendEvents(ownerID, inbox string, ids []string, state string, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		seq, err := s.nextCCSeq(tx, ownerID, "event")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO message_events(owner_id, seq, message_id, inbox, state, at) VALUES(?, ?, ?, ?, ?, ?)`,
			ownerID, seq, id, inbox, state, at.UnixNano()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) PullEvents(ownerID string, after uint64, limit int, now time.Time) ([]StateEvent, bool, uint64, error) {
	head, err := s.EventHead(ownerID, now)
	if err != nil {
		return nil, false, 0, err
	}
	if limit <= 0 {
		limit = copyPullDefault
	}
	rows, err := s.db.Query(`SELECT seq, message_id, inbox, state, at FROM message_events
WHERE owner_id = ? AND seq > ? AND at > ? ORDER BY seq LIMIT ?`, ownerID, after, now.Add(-MessageCopyRetention).UnixNano(), limit+1)
	if err != nil {
		return nil, false, 0, err
	}
	defer rows.Close()
	var out []StateEvent
	for rows.Next() {
		var e StateEvent
		var at int64
		if err := rows.Scan(&e.Seq, &e.MessageID, &e.Inbox, &e.State, &at); err != nil {
			return nil, false, 0, err
		}
		e.At = time.Unix(0, at)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, 0, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, head, nil
}

func (s *Store) EventHead(ownerID string, _ time.Time) (uint64, error) {
	var seq uint64
	err := s.db.QueryRow(`SELECT next_seq FROM message_cc_seq WHERE owner_id = ? AND kind = 'event'`, ownerID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

func (s *Store) EventsAfter(ownerID string, after uint64, limit int, now time.Time) ([]StateEvent, uint64, bool, error) {
	events, more, head, err := s.PullEvents(ownerID, after, limit, now)
	if err != nil {
		return nil, 0, false, err
	}
	return events, head, more, nil
}

func (s *Store) PurgeCopies(now time.Time) error {
	if _, err := s.db.Exec(`DELETE FROM message_copies WHERE expires_at <= ?`, now.UnixNano()); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM message_events WHERE at <= ?`, now.Add(-MessageCopyRetention).UnixNano())
	return err
}

// --- memory fallback (a Backend without MessageCopyStore) ---

type memCopyBucket struct {
	nextCopy  uint64
	nextEvent uint64
	copies    []Copy
	events    []StateEvent
}

func (m *memoryMessages) forgetOwner(ownerID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.msgs, ownerID)
	delete(m.regs, ownerID)
	delete(m.cards, ownerID)
	delete(m.copies, ownerID)
}

func (m *memoryMessages) bucket(ownerID string) *memCopyBucket {
	m.init(ownerID)
	if m.copies == nil {
		m.copies = map[string]*memCopyBucket{}
	}
	if m.copies[ownerID] == nil {
		m.copies[ownerID] = &memCopyBucket{}
	}
	return m.copies[ownerID]
}

func (m *memoryMessages) AppendCopy(ownerID string, c Copy) (uint64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.bucket(ownerID)
	now := c.CreatedAt
	if now.IsZero() {
		now = time.Now()
	}
	live := b.copies[:0]
	for _, old := range b.copies {
		if old.ExpiresAt.After(now) {
			live = append(live, old)
		}
	}
	b.copies = live
	for _, old := range b.copies {
		if old.MessageID == c.MessageID {
			return old.Seq, true, nil
		}
	}
	nbytes := len(c.Envelope) + len(c.Credential)
	for {
		count, bytes := len(b.copies), 0
		for _, old := range b.copies {
			bytes += len(old.Envelope) + len(old.Credential)
		}
		if count < maxMessageCopies && bytes+nbytes <= maxMessageCopyBytes {
			break
		}
		victim := -1
		for i, old := range b.copies {
			msg := m.msgs[ownerID][old.MessageID]
			exists := msg != nil
			state := ""
			if exists {
				state = msg.state.State
			}
			if !messagePending(state, exists) {
				victim = i
				break
			}
		}
		if victim < 0 {
			return 0, false, ErrCopySummary
		}
		b.copies = append(b.copies[:victim], b.copies[victim+1:]...)
	}
	b.nextCopy++
	c.Seq = b.nextCopy
	c.CreatedAt = now
	b.copies = append(b.copies, c)
	return c.Seq, false, nil
}

func (m *memoryMessages) PullCopies(ownerID string, after uint64, limit int, now time.Time) ([]Copy, bool, uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.copies[ownerID]
	if b == nil {
		return nil, false, 0, nil
	}
	if limit <= 0 {
		limit = copyPullDefault
	}
	var out []Copy
	for _, c := range b.copies {
		if c.Seq > after && c.ExpiresAt.After(now) {
			out = append(out, c)
		}
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, b.nextCopy, nil
}

func (m *memoryMessages) CopyHead(ownerID string, _ time.Time) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.copies[ownerID] == nil {
		return 0, nil
	}
	return m.copies[ownerID].nextCopy, nil
}

func (m *memoryMessages) AppendEvents(ownerID, inbox string, ids []string, state string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.bucket(ownerID)
	for _, id := range ids {
		b.nextEvent++
		b.events = append(b.events, StateEvent{Seq: b.nextEvent, MessageID: id, Inbox: inbox, State: state, At: at})
	}
	return nil
}

func (m *memoryMessages) PullEvents(ownerID string, after uint64, limit int, now time.Time) ([]StateEvent, bool, uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.copies[ownerID]
	if b == nil {
		return nil, false, 0, nil
	}
	if limit <= 0 {
		limit = copyPullDefault
	}
	cut := now.Add(-MessageCopyRetention)
	var out []StateEvent
	for _, e := range b.events {
		if e.Seq > after && e.At.After(cut) {
			out = append(out, e)
		}
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, b.nextEvent, nil
}

func (m *memoryMessages) EventHead(ownerID string, _ time.Time) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.copies[ownerID] == nil {
		return 0, nil
	}
	return m.copies[ownerID].nextEvent, nil
}

func (m *memoryMessages) EventsAfter(ownerID string, after uint64, limit int, now time.Time) ([]StateEvent, uint64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	events, more, head, err := m.pullEventsLocked(ownerID, after, limit, now)
	return events, head, more, err
}

func (m *memoryMessages) pullEventsLocked(ownerID string, after uint64, limit int, now time.Time) ([]StateEvent, bool, uint64, error) {
	b := m.copies[ownerID]
	if b == nil {
		return nil, false, 0, nil
	}
	if limit <= 0 {
		limit = copyPullDefault
	}
	cut := now.Add(-MessageCopyRetention)
	var out []StateEvent
	for _, e := range b.events {
		if e.Seq > after && e.At.After(cut) {
			out = append(out, e)
		}
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, b.nextEvent, nil
}

func (m *memoryMessages) PurgeCopies(now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cut := now.Add(-MessageCopyRetention)
	for _, b := range m.copies {
		live := b.copies[:0]
		for _, c := range b.copies {
			if c.ExpiresAt.After(now) {
				live = append(live, c)
			}
		}
		b.copies = live
		ev := b.events[:0]
		for _, e := range b.events {
			if e.At.After(cut) {
				ev = append(ev, e)
			}
		}
		b.events = ev
	}
	return nil
}

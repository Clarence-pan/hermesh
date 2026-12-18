package owner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	localv1 "github.com/hermeshai/hermesh/gen/go/hermesh/local/v1"
	relayv1 "github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1"
	"github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1/relayv1connect"
	"github.com/hermeshai/hermesh/pkg/identity"
)

// 任务抄送在本机的明文。状态事件可能比信封先到：先按 message_id 记下，
// 信封到达后再套上。没有本机钥匙的信封直接跳过，游标照样往前走。

type copyAtt struct {
	Filename string `json:"filename"`
	Size     uint64 `json:"size"`
	Type     string `json:"type,omitempty"`
	Content  []byte `json:"content,omitempty"`
	Omitted  bool   `json:"omitted,omitempty"`
}

type copyRow struct {
	Seq           uint64
	MessageID     string
	Inbox         string
	Session       string
	SenderID      string
	SenderKind    string
	Subject       string
	Text          string
	Summary       string
	SentAt        int64
	State         string
	StateSeq      uint64
	StateAt       int64
	ExpiresAt     int64
	SummaryOnly   bool
	TextTruncated bool
	Attachments   []copyAtt
}

func (s *store) ccCursor(kind string) (uint64, error) {
	var seq uint64
	err := s.db.QueryRow(`SELECT seq FROM message_cc_cursor WHERE kind=?`, kind).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

func (s *store) setCCCursor(kind string, seq uint64) error {
	_, err := s.db.Exec(`INSERT INTO message_cc_cursor(kind, seq) VALUES(?, ?)
ON CONFLICT(kind) DO UPDATE SET seq=excluded.seq WHERE excluded.seq > message_cc_cursor.seq`, kind, seq)
	return err
}

// applyMessageState 记下一条状态。比已有状态更旧的 seq 丢掉。抄送还没到时先放进 pending。
func (s *store) applyMessageState(messageID, inbox, state string, seq uint64, at int64) (bool, error) {
	if messageID == "" || seq == 0 || state == "" {
		return false, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE message_copies SET state=?, state_seq=?, state_at=? WHERE message_id=? AND state_seq < ?`,
		state, seq, at, messageID, seq)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if _, err := tx.Exec(`DELETE FROM message_copy_pending WHERE message_id=?`, messageID); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	var have int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM message_copies WHERE message_id=?`, messageID).Scan(&have); err != nil {
		return false, err
	}
	if have > 0 {
		return false, tx.Commit()
	}
	res, err = tx.Exec(`INSERT INTO message_copy_pending(message_id, seq, inbox, state, at) VALUES(?,?,?,?,?)
ON CONFLICT(message_id) DO UPDATE SET seq=excluded.seq, inbox=excluded.inbox, state=excluded.state, at=excluded.at
WHERE excluded.seq > message_copy_pending.seq`, messageID, seq, inbox, state, at)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, tx.Commit()
}

// upsertMessageCopy 写入解开的抄送。更旧的 seq 不覆盖。pending 里更新的状态会盖过 waiting。
func (s *store) upsertMessageCopy(c copyRow) (bool, error) {
	if c.MessageID == "" || c.Seq == 0 {
		return false, nil
	}
	raw, err := json.Marshal(c.Attachments)
	if err != nil {
		return false, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cur uint64
	err = tx.QueryRow(`SELECT seq FROM message_copies WHERE message_id=?`, c.MessageID).Scan(&cur)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil && c.Seq <= cur {
		return false, tx.Commit()
	}
	state, stateSeq, stateAt := "waiting", uint64(0), c.SentAt
	var pSeq uint64
	var pState string
	var pAt int64
	perr := tx.QueryRow(`SELECT seq, state, at FROM message_copy_pending WHERE message_id=?`, c.MessageID).Scan(&pSeq, &pState, &pAt)
	if perr == nil && pSeq > stateSeq {
		state, stateSeq, stateAt = pState, pSeq, pAt
	}
	_, err = tx.Exec(`INSERT INTO message_copies(
message_id, seq, inbox, session, sender_id, sender_kind, subject, text, summary, sent_at,
state, state_seq, state_at, expires_at, summary_only, text_truncated, attachments)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(message_id) DO UPDATE SET
  seq=excluded.seq, inbox=excluded.inbox, session=excluded.session, sender_id=excluded.sender_id,
  sender_kind=excluded.sender_kind, subject=excluded.subject, text=excluded.text, summary=excluded.summary,
  sent_at=excluded.sent_at, expires_at=excluded.expires_at, summary_only=excluded.summary_only,
  text_truncated=excluded.text_truncated, attachments=excluded.attachments,
  state=CASE WHEN message_copies.state_seq > excluded.state_seq THEN message_copies.state ELSE excluded.state END,
  state_seq=CASE WHEN message_copies.state_seq > excluded.state_seq THEN message_copies.state_seq ELSE excluded.state_seq END,
  state_at=CASE WHEN message_copies.state_seq > excluded.state_seq THEN message_copies.state_at ELSE excluded.state_at END
WHERE excluded.seq >= message_copies.seq`,
		c.MessageID, c.Seq, c.Inbox, c.Session, c.SenderID, c.SenderKind, c.Subject, c.Text, c.Summary, c.SentAt,
		state, stateSeq, stateAt, c.ExpiresAt, boolInt(c.SummaryOnly), boolInt(c.TextTruncated), string(raw))
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM message_copy_pending WHERE message_id=? AND seq <= (SELECT state_seq FROM message_copies WHERE message_id=?)`, c.MessageID, c.MessageID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *store) listMessageCopies() ([]copyRow, error) {
	rows, err := s.db.Query(`SELECT message_id, seq, inbox, session, sender_id, sender_kind, subject, text, summary,
sent_at, state, state_seq, state_at, expires_at, summary_only, text_truncated, attachments
FROM message_copies ORDER BY inbox, sent_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []copyRow
	for rows.Next() {
		c, err := scanCopy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *store) getMessageCopy(id string) (copyRow, bool, error) {
	row := s.db.QueryRow(`SELECT message_id, seq, inbox, session, sender_id, sender_kind, subject, text, summary,
sent_at, state, state_seq, state_at, expires_at, summary_only, text_truncated, attachments
FROM message_copies WHERE message_id=?`, id)
	c, err := scanCopy(row)
	if errors.Is(err, sql.ErrNoRows) {
		return copyRow{}, false, nil
	}
	if err != nil {
		return copyRow{}, false, err
	}
	return c, true, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCopy(row rowScanner) (copyRow, error) {
	var c copyRow
	var summaryOnly, truncated int
	var raw string
	err := row.Scan(&c.MessageID, &c.Seq, &c.Inbox, &c.Session, &c.SenderID, &c.SenderKind, &c.Subject, &c.Text, &c.Summary,
		&c.SentAt, &c.State, &c.StateSeq, &c.StateAt, &c.ExpiresAt, &summaryOnly, &truncated, &raw)
	if err != nil {
		return copyRow{}, err
	}
	c.SummaryOnly, c.TextTruncated = summaryOnly != 0, truncated != 0
	if raw != "" && raw != "[]" {
		_ = json.Unmarshal([]byte(raw), &c.Attachments)
	}
	return c, nil
}

func copySummaryLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	r := []rune(line)
	if len(r) > 240 {
		return string(r[:240])
	}
	return line
}

func copyPending(state string) bool {
	return state == "waiting" || state == "taken"
}

func (o *Owner) pullMessageCopies(ctx context.Context, ctl relayv1connect.OwnerControlServiceClient) (int, error) {
	if ctl == nil {
		return 0, nil
	}
	o.ccMu.Lock()
	defer o.ccMu.Unlock()
	changed, err := o.pullMessageEvents(ctx, ctl)
	n, err2 := o.pullMessageCopyRecords(ctx, ctl)
	changed += n
	if changed > 0 {
		o.messageCopyVersion.Add(1)
		if o.log != nil {
			o.log.Info("message copies updated", "count", changed)
		}
		if o.rep != nil {
			o.rep.kick()
		}
	}
	if err != nil {
		return changed, err
	}
	return changed, err2
}

func (o *Owner) pullMessageEvents(ctx context.Context, ctl relayv1connect.OwnerControlServiceClient) (int, error) {
	changed := 0
	after, err := o.st.ccCursor("event")
	if err != nil {
		return 0, err
	}
	for page := 0; page < 8; page++ {
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		res, err := ctl.PullMessageStateEvents(pctx, &relayv1.PullMessageStateEventsRequest{AfterSeq: after, Limit: 64})
		cancel()
		if err != nil {
			if connect.CodeOf(err) == connect.CodeUnimplemented {
				return changed, nil
			}
			return changed, err
		}
		var max uint64
		for _, e := range res.GetEvents() {
			if e.GetSeq() > max {
				max = e.GetSeq()
			}
			ok, err := o.st.applyMessageState(e.GetMessageId(), e.GetInbox(), e.GetState(), e.GetSeq(), millis(e.GetAt().AsTime()))
			if err != nil {
				return changed, err
			}
			if ok {
				changed++
			}
		}
		if !res.GetHasMore() && res.GetHeadSeq() > max {
			max = res.GetHeadSeq()
		}
		if max > after {
			if err := o.st.setCCCursor("event", max); err != nil {
				return changed, err
			}
			after = max
		}
		if !res.GetHasMore() || len(res.GetEvents()) == 0 {
			break
		}
	}
	return changed, nil
}

func (o *Owner) pullMessageCopyRecords(ctx context.Context, ctl relayv1connect.OwnerControlServiceClient) (int, error) {
	o.mu.Lock()
	device, trust := o.device, o.trust
	o.mu.Unlock()
	if device == nil || trust == nil {
		return 0, nil
	}
	priv, _, err := o.syncPrivateKey()
	if err != nil {
		return 0, err
	}
	deviceKeyID := identity.KeyID(device.Public())
	changed := 0
	after, err := o.st.ccCursor("copy")
	if err != nil {
		return 0, err
	}
	for page := 0; page < 8; page++ {
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		res, err := ctl.PullMessageCopies(pctx, &relayv1.PullMessageCopiesRequest{AfterSeq: after, Limit: 64})
		cancel()
		if err != nil {
			if connect.CodeOf(err) == connect.CodeUnimplemented {
				return changed, nil
			}
			return changed, err
		}
		var max uint64
		for _, rec := range res.GetCopies() {
			if rec.GetSeq() > max {
				max = rec.GetSeq()
			}
			opened, err := identity.OpenMessageCopy(trust, deviceKeyID, priv, rec.GetEnvelope(), rec.GetSenderCredential(), time.Now())
			if err != nil {
				// 新设备、已轮换的同步钥匙，或解不开的信封：跳过并推进游标，避免卡住后面的抄送。
				if o.log != nil {
					o.log.Debug("message copy skipped", "id", rec.GetMessageId(), "seq", rec.GetSeq(), "err", err)
				}
				continue
			}
			row := copyFromOpened(opened, rec.GetSeq())
			ok, err := o.st.upsertMessageCopy(row)
			if err != nil {
				return changed, err
			}
			if ok {
				changed++
			}
		}
		if !res.GetHasMore() && res.GetHeadSeq() > max {
			max = res.GetHeadSeq()
		}
		if max > after {
			if err := o.st.setCCCursor("copy", max); err != nil {
				return changed, err
			}
			after = max
		}
		if !res.GetHasMore() || len(res.GetCopies()) == 0 {
			break
		}
	}
	return changed, nil
}

func copyFromOpened(opened *identity.OpenedMessageCopy, seq uint64) copyRow {
	msg := opened.Payload.GetMessage()
	atts := make([]copyAtt, 0, len(opened.Payload.GetAttachments()))
	for _, a := range opened.Payload.GetAttachments() {
		atts = append(atts, copyAtt{
			Filename: a.GetFilename(), Size: a.GetSizeBytes(), Type: a.GetContentType(),
			Content: append([]byte(nil), a.GetContent()...), Omitted: a.GetContentOmitted(),
		})
	}
	sent := millis(msg.GetSentAt().AsTime())
	return copyRow{
		Seq: seq, MessageID: msg.GetMessageId(), Inbox: opened.Payload.GetTargetInbox(), Session: opened.Payload.GetTargetSession(),
		SenderID: opened.SenderID, SenderKind: opened.Envelope.GetSenderKind(), Subject: msg.GetSubject(), Text: msg.GetText(),
		Summary: copySummaryLine(msg.GetText()), SentAt: sent, StateAt: sent,
		ExpiresAt:   millis(opened.Envelope.GetExpiresAt().AsTime()),
		SummaryOnly: opened.Payload.GetSummaryOnly(), TextTruncated: opened.Payload.GetTextTruncated(), Attachments: atts,
	}
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func (o *Owner) listMessageCopies() (*localv1.ListMessageCopiesResponse, error) {
	rows, err := o.st.listMessageCopies()
	if err != nil {
		return nil, err
	}
	var out []*localv1.MachineMessageCopies
	var cur *localv1.MachineMessageCopies
	for _, row := range rows {
		if cur == nil || cur.MachineId != row.Inbox {
			cur = &localv1.MachineMessageCopies{MachineId: row.Inbox}
			out = append(out, cur)
		}
		if copyPending(row.State) {
			cur.PendingCount++
		}
		if len(cur.Latest) < 8 {
			cur.Latest = append(cur.Latest, summaryOf(row))
		}
	}
	return &localv1.ListMessageCopiesResponse{Machines: out}, nil
}

func (o *Owner) getMessageCopy(id string) (*localv1.GetMessageCopyResponse, error) {
	row, ok, err := o.st.getMessageCopy(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such message copy"))
	}
	atts := make([]*localv1.MessageCopyAttachmentView, 0, len(row.Attachments))
	for _, a := range row.Attachments {
		atts = append(atts, &localv1.MessageCopyAttachmentView{
			Filename: a.Filename, SizeBytes: a.Size, ContentType: a.Type, Content: a.Content, ContentOmitted: a.Omitted,
		})
	}
	sum := summaryOf(row)
	sum.AttachmentCount = uint32(len(atts))
	return &localv1.GetMessageCopyResponse{Summary: sum, Text: row.Text, Attachments: atts}, nil
}

func summaryOf(row copyRow) *localv1.MessageCopySummary {
	return &localv1.MessageCopySummary{
		MessageId: row.MessageID, Inbox: row.Inbox, Session: row.Session, SenderId: row.SenderID,
		Subject: row.Subject, Summary: row.Summary, State: row.State,
		SentAt: timestamppb.New(time.UnixMilli(row.SentAt)), StateAt: timestamppb.New(time.UnixMilli(row.StateAt)),
		SummaryOnly: row.SummaryOnly, TextTruncated: row.TextTruncated,
		AttachmentCount: uint32(len(row.Attachments)), Pending: copyPending(row.State),
	}
}

func (l *localService) ListMessageCopies(context.Context, *localv1.ListMessageCopiesRequest) (*localv1.ListMessageCopiesResponse, error) {
	return l.o().listMessageCopies()
}

func (l *localService) GetMessageCopy(_ context.Context, req *localv1.GetMessageCopyRequest) (*localv1.GetMessageCopyResponse, error) {
	if req.GetMessageId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("message id required"))
	}
	return l.o().getMessageCopy(req.GetMessageId())
}

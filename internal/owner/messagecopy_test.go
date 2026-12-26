package owner

import (
	"path/filepath"
	"testing"
)

func TestMessageCopyOutOfOrderMerge(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "owner.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()

	// 状态先到：先记下 handled，抄送随后到达时直接是 handled，而不是 waiting。
	ok, err := st.applyMessageState("msg_1", "m_a", "handled", 5, 2_000)
	if err != nil || !ok {
		t.Fatalf("buffer state: %v %v", ok, err)
	}
	ok, err = st.upsertMessageCopy(copyRow{
		Seq: 1, MessageID: "msg_1", Inbox: "m_a", Session: "s_1", SenderID: "c_me",
		Subject: "ship", Text: "ship the patch\nthen watch", Summary: "ship the patch", SentAt: 1_000,
	})
	if err != nil || !ok {
		t.Fatalf("copy after state: %v %v", ok, err)
	}
	row, found, err := st.getMessageCopy("msg_1")
	if err != nil || !found || row.State != "handled" || row.StateSeq != 5 || row.Summary != "ship the patch" {
		t.Fatalf("merged: %+v %v %v", row, found, err)
	}

	// 更旧的 waiting 不能把 handled 盖回去。更新的 taken 可以。
	if ok, err = st.applyMessageState("msg_1", "m_a", "waiting", 2, 3_000); err != nil || ok {
		t.Fatalf("older event should not apply: %v %v", ok, err)
	}
	if ok, err = st.applyMessageState("msg_1", "m_a", "taken", 6, 4_000); err != nil || !ok {
		t.Fatalf("newer taken: %v %v", ok, err)
	}
	row, _, _ = st.getMessageCopy("msg_1")
	if row.State != "taken" || row.StateSeq != 6 || !copyPending(row.State) {
		t.Fatalf("taken stays pending: %+v", row)
	}

	// 更小的 seq 不能覆盖已经解开的正文。
	if ok, err = st.upsertMessageCopy(copyRow{Seq: 1, MessageID: "msg_1", Text: "replaced"}); err != nil || ok {
		t.Fatalf("older copy should not replace: %v %v", ok, err)
	}
	row, _, _ = st.getMessageCopy("msg_1")
	if row.Text != "ship the patch\nthen watch" {
		t.Fatalf("text replaced: %s", row.Text)
	}

	if err := st.setCCCursor("copy", 4); err != nil {
		t.Fatal(err)
	}
	if err := st.setCCCursor("copy", 2); err != nil {
		t.Fatal(err)
	}
	seq, err := st.ccCursor("copy")
	if err != nil || seq != 4 {
		t.Fatalf("cursor went backwards: %d %v", seq, err)
	}

	o := &Owner{st: st}
	listed, err := o.listMessageCopies()
	if err != nil || len(listed.Machines) != 1 || listed.Machines[0].PendingCount != 1 || !listed.Machines[0].Latest[0].Pending {
		t.Fatalf("list: %+v %v", listed, err)
	}
	got, err := o.getMessageCopy("msg_1")
	if err != nil || got.Text != row.Text || got.Summary.GetState() != "taken" {
		t.Fatalf("get: %+v %v", got, err)
	}
}

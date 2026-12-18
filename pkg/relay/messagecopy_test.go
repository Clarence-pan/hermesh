package relay

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	inboxv1 "github.com/hermeshai/hermesh/gen/go/hermesh/inbox/v1"
	relayv1 "github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1"
	"github.com/hermeshai/hermesh/pkg/identity"
)

func TestMessageCopyStoreQuotaTTLAndErase(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mem := &memoryMessages{}
	for name, cs := range map[string]MessageCopyStore{"sqlite": st, "memory": mem} {
		t.Run(name, func(t *testing.T) {
			const owner = "o_cc"
			now := time.Now()
			blob := bytes.Repeat([]byte("x"), 2<<20)
			var first uint64
			for i := 0; i < 32; i++ {
				seq, dup, err := cs.AppendCopy(owner, Copy{
					MessageID: "msg_old_" + string(rune('a'+i)), SenderID: "m_a", TargetInbox: "m_b",
					Envelope: blob, Credential: []byte{1}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
				})
				if err != nil || dup || seq == 0 {
					t.Fatalf("copy %d: seq %d dup %v err %v", i, seq, dup, err)
				}
				if i == 0 {
					first = seq
				}
			}
			// 没有对应消息的副本是终态，配额满了就淘汰最老的。
			seq, dup, err := cs.AppendCopy(owner, Copy{
				MessageID: "msg_new", SenderID: "m_a", TargetInbox: "m_b",
				Envelope: blob, Credential: []byte{1}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
			if err != nil || dup || seq <= first {
				t.Fatalf("evict terminal: seq %d dup %v err %v", seq, dup, err)
			}
			again, dup, err := cs.AppendCopy(owner, Copy{MessageID: "msg_new", Envelope: blob, Credential: []byte{1}, CreatedAt: now, ExpiresAt: now.Add(time.Hour)})
			if err != nil || !dup || again != seq {
				t.Fatalf("idempotent: %d %v %v", again, dup, err)
			}
			gone, _, head, err := cs.PullCopies(owner, first-1, 10, now)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range gone {
				if c.Seq == first {
					t.Fatal("oldest terminal copy was not evicted")
				}
			}
			if head < seq {
				t.Fatalf("head rewound: %d < %d", head, seq)
			}

			other, _, err := cs.AppendCopy("o_other", Copy{
				MessageID: "msg_other", Envelope: []byte("y"), Credential: []byte{1}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
			if err != nil || other != 1 {
				t.Fatalf("per-owner seq: %d %v", other, err)
			}

			old := now.Add(-time.Minute)
			if _, _, err := cs.AppendCopy(owner, Copy{
				MessageID: "msg_expired", Envelope: []byte("z"), Credential: []byte{1}, CreatedAt: old, ExpiresAt: old,
			}); err != nil {
				t.Fatal(err)
			}
			live, _, head2, err := cs.PullCopies(owner, 0, 100, now)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range live {
				if c.MessageID == "msg_expired" {
					t.Fatal("expired copy was pulled")
				}
			}
			if err := cs.PurgeCopies(now); err != nil {
				t.Fatal(err)
			}
			if head3, err := cs.CopyHead(owner, now); err != nil || head3 < head2 {
				t.Fatalf("purge rewound head: %d %d %v", head3, head2, err)
			}
		})
	}

	// waiting 占满配额时不能淘汰，只能让发送端改发摘要。
	now := time.Now()
	blob := bytes.Repeat([]byte("x"), 2<<20)
	// 31 份 2 MiB 还在 64 MiB 以内；第 32 份超限，且 waiting 不能被淘汰。
	for i := 0; i < 31; i++ {
		id := "msg_pend_" + string(rune('a'+i))
		if err := st.PutMessage("o_full", Message{ID: id, Inbox: "m_b", Sealed: []byte("s"), ReceivedAt: now, ExpiresAt: now.Add(time.Hour), SenderID: "m_a"}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := st.AppendCopy("o_full", Copy{
			MessageID: id, SenderID: "m_a", TargetInbox: "m_b", Envelope: blob, Credential: []byte{1}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.AppendCopy("o_full", Copy{
		MessageID: "msg_overflow", Envelope: blob, Credential: []byte{1}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != ErrCopySummary {
		t.Fatalf("pending quota: %v", err)
	}

	if err := st.AppendEvents("o_full", "m_b", []string{"msg_pend_a"}, "taken", now); err != nil {
		t.Fatal(err)
	}
	ev, _, head, err := st.PullEvents("o_full", 0, 10, now)
	if err != nil || len(ev) != 1 || ev[0].State != "taken" || head != ev[0].Seq {
		t.Fatalf("events: %+v head %d %v", ev, head, err)
	}
	if err := st.EraseOwner("o_full", "e1", &identityv1.Signed{}, &identityv1.RootChain{}, now); err != nil {
		t.Fatal(err)
	}
	if copies, _, _, err := st.PullCopies("o_full", 0, 10, now); err != nil || len(copies) != 0 {
		t.Fatalf("erase copies: %+v %v", copies, err)
	}
	if events, _, h, err := st.PullEvents("o_full", 0, 10, now); err != nil || len(events) != 0 || h != 0 {
		t.Fatalf("erase events: %+v head %d %v", events, h, err)
	}
}

func TestAppendMessageCopySenderAndStateEvents(t *testing.T) {
	l := newHoldLab(t)
	s := l.nodes[0]
	tn, err := s.loadTenant(l.owner)
	if err != nil {
		t.Fatal(err)
	}
	targetKey, _ := identity.GenerateKey()
	targetSPKI := identity.MarshalPublicKey(targetKey.Public())
	targetID := identity.MachineID(targetSPKI)
	targetCert := l.sign(&identityv1.MachineCert{OwnerId: l.owner, MachineId: targetID, MachinePublicKey: targetSPKI, IssuedAt: timestamppb.Now()}, l.root)
	if err := s.store.PutMachineCert(l.owner, targetID, targetCert); err != nil {
		t.Fatal(err)
	}
	sender, _ := identity.GenerateKey()
	senderSPKI := identity.MarshalPublicKey(sender.Public())
	senderID := identity.MachineID(senderSPKI)
	senderCert := l.sign(&identityv1.MachineCert{OwnerId: l.owner, MachineId: senderID, MachinePublicKey: senderSPKI, IssuedAt: timestamppb.Now()}, l.root)
	msgID := "msg_01arz3ndektsv4rrffq69g5fav"
	msg := &inboxv1.Message{
		MessageId: msgID,
		From:      &inboxv1.Address{Inbox: senderID},
		To:        &inboxv1.Address{Inbox: targetID, Session: "s_job"},
		SentAt:    timestamppb.Now(),
		Text:      "do the task",
	}
	signed, err := identity.Sign(msg, sender)
	if err != nil {
		t.Fatal(err)
	}
	dev, _ := identity.GenerateKey()
	syncPriv, syncPub, _ := identity.NewSyncKey()
	payload, err := identity.BuildMessageCopyPayload(msg, signed, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	env, err := identity.SealMessageCopy(sender, l.owner, "machine", senderID, payload, []identity.SyncRecipient{{
		DeviceKeyID: identity.KeyID(dev.Public()), PublicKey: syncPub,
	}}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	senderCtx := context.WithValue(context.Background(), peerKey{}, &peer{
		t: tn, role: relayv1.Role_ROLE_MACHINE,
		subject: &identity.Subject{ID: senderID, PublicKey: sender.Public()},
	})
	ms := &messageService{s: s}
	wake := make(chan struct{}, 4)
	s.mu.Lock()
	tn.ownerWatchers[wake] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(tn.ownerWatchers, wake)
		s.mu.Unlock()
	}()
	if _, err := ms.Send(senderCtx, &relayv1.SendSealedRequest{Message: &relayv1.SealedMessage{Inbox: targetID, MessageId: msgID, Sealed: []byte("sealed")}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wake:
	default:
		t.Fatal("send did not wake the owner watch")
	}
	res, err := ms.AppendMessageCopy(senderCtx, &relayv1.AppendMessageCopyRequest{Envelope: env, SenderCredential: senderCert})
	if err != nil || res.GetSeq() == 0 {
		t.Fatalf("append: %+v %v", res, err)
	}
	again, err := ms.AppendMessageCopy(senderCtx, &relayv1.AppendMessageCopyRequest{Envelope: env, SenderCredential: senderCert})
	if err != nil || again.GetSeq() != res.GetSeq() {
		t.Fatalf("idempotent append: %+v %v", again, err)
	}
	other, _ := identity.GenerateKey()
	otherSPKI := identity.MarshalPublicKey(other.Public())
	otherID := identity.MachineID(otherSPKI)
	otherCert := l.sign(&identityv1.MachineCert{OwnerId: l.owner, MachineId: otherID, MachinePublicKey: otherSPKI, IssuedAt: timestamppb.Now()}, l.root)
	forgedEnv := &identityv1.MessageCopyEnvelope{}
	if err := identity.Unverified(env, forgedEnv); err != nil {
		t.Fatal(err)
	}
	forgedEnv.SenderId = otherID
	forged, err := identity.Sign(forgedEnv, other)
	if err != nil {
		t.Fatal(err)
	}
	otherCtx := context.WithValue(context.Background(), peerKey{}, &peer{
		t: tn, role: relayv1.Role_ROLE_MACHINE,
		subject: &identity.Subject{ID: otherID, PublicKey: other.Public()},
	})
	if _, err := ms.AppendMessageCopy(otherCtx, &relayv1.AppendMessageCopyRequest{Envelope: forged, SenderCredential: otherCert}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("spoofed sender: %v", err)
	}

	targetCtx := context.WithValue(context.Background(), peerKey{}, &peer{
		t: tn, role: relayv1.Role_ROLE_MACHINE,
		subject: &identity.Subject{ID: targetID, PublicKey: targetKey.Public()},
	})
	peek, err := ms.Fetch(targetCtx, &relayv1.FetchMessagesRequest{Peek: true, Limit: 10})
	if err != nil || len(peek.Messages) != 1 {
		t.Fatalf("peek: %+v %v", peek, err)
	}
	if ev, _, _, err := s.copyStore().PullEvents(l.owner, 0, 20, time.Now()); err != nil || len(ev) != 1 || ev[0].State != "waiting" {
		t.Fatalf("peek must not add taken: %+v %v", ev, err)
	}
	if _, err := ms.Fetch(targetCtx, &relayv1.FetchMessagesRequest{Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if w, err := s.messageStore().WaitingMessages(l.owner, targetID); err != nil || len(w) != 1 || w[0].ID != msgID {
		t.Fatalf("taken stays sealed and waiting: %+v %v", w, err)
	}
	if _, err := ms.Ack(targetCtx, &relayv1.AckMessagesRequest{Acks: []*relayv1.MessageAck{{MessageId: msgID, Outcome: "handled"}}}); err != nil {
		t.Fatal(err)
	}
	ev, _, _, err := s.copyStore().PullEvents(l.owner, 0, 20, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, e := range ev {
		if e.MessageID == msgID {
			states = append(states, e.State)
		}
	}
	if len(states) != 3 || states[0] != "waiting" || states[1] != "taken" || states[2] != "handled" {
		t.Fatalf("states: %v", states)
	}
	clientKey, _ := identity.GenerateKey()
	cspki := identity.MarshalPublicKey(clientKey.Public())
	cid := identity.ClientID(cspki)
	grant := l.sign(&identityv1.Grant{
		OwnerId: l.owner, GrantId: "g_cc", Version: 1, ClientId: cid, ClientPublicKey: cspki,
		NotBefore: timestamppb.Now(), ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	}, l.root)
	cmsgID := "msg_01arz3ndektsv4rrffq69g5faw"
	cmsg := &inboxv1.Message{MessageId: cmsgID, From: &inboxv1.Address{Inbox: cid}, To: &inboxv1.Address{Inbox: targetID}, SentAt: timestamppb.Now(), Text: "from the cli"}
	csigned, err := identity.Sign(cmsg, clientKey)
	if err != nil {
		t.Fatal(err)
	}
	cpayload, err := identity.BuildMessageCopyPayload(cmsg, csigned, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	cenv, err := identity.SealMessageCopy(clientKey, l.owner, "client", cid, cpayload, []identity.SyncRecipient{{
		DeviceKeyID: identity.KeyID(dev.Public()), PublicKey: syncPub,
	}}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	clientCtx := context.WithValue(context.Background(), peerKey{}, &peer{
		t: tn, role: relayv1.Role_ROLE_CLIENT, subject: &identity.Subject{ID: cid, PublicKey: clientKey.Public()},
	})
	if _, err := ms.Send(clientCtx, &relayv1.SendSealedRequest{Message: &relayv1.SealedMessage{Inbox: targetID, MessageId: cmsgID, Sealed: []byte("cli")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.AppendMessageCopy(clientCtx, &relayv1.AppendMessageCopyRequest{Envelope: cenv, SenderCredential: grant}); err != nil {
		t.Fatalf("client grant copy: %v", err)
	}
	heldID := "msg_01arz3ndektsv4rrffq69g5fax"
	refusedID := "msg_01arz3ndektsv4rrffq69g5fay"
	for _, id := range []string{heldID, refusedID} {
		if _, err := ms.Send(senderCtx, &relayv1.SendSealedRequest{Message: &relayv1.SealedMessage{Inbox: targetID, MessageId: id, Sealed: []byte(id)}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ms.Ack(targetCtx, &relayv1.AckMessagesRequest{Acks: []*relayv1.MessageAck{
		{MessageId: heldID, Outcome: "held"},
		{MessageId: refusedID, Outcome: "refused"},
	}}); err != nil {
		t.Fatal(err)
	}
	expID := "msg_01arz3ndektsv4rrffq69g5faz"
	past := time.Now().Add(-time.Minute)
	if err := s.messageStore().PutMessage(l.owner, Message{ID: expID, Inbox: targetID, Sealed: []byte("old"), ReceivedAt: past, ExpiresAt: past, SenderID: senderID}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.expiredAt = time.Time{}
	s.mu.Unlock()
	s.maybeExpire()
	ev, _, _, err = s.copyStore().PullEvents(l.owner, 0, 40, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, e := range ev {
		got[e.MessageID] = append(got[e.MessageID], e.State)
	}
	if len(got[heldID]) == 0 || got[heldID][len(got[heldID])-1] != "held" || got[refusedID][len(got[refusedID])-1] != "refused" || got[expID][len(got[expID])-1] != "expired" {
		t.Fatalf("terminal states: %+v", got)
	}
	// taken 仍留着 sealed；handled 才是终态。
	rec, ok, err := s.messageStore().LookupMessage(l.owner, msgID)
	if err != nil || !ok || rec.State != "handled" || rec.SenderID != senderID {
		t.Fatalf("lookup: %+v %v %v", rec, ok, err)
	}
	sent := &relayv1.OwnerUpdate{}
	heads := map[string]uint64{}
	u, err := s.ownerUpdate(tn, "", sent, &heads)
	if err != nil || u.GetMessageCopies().GetHeadSeq() == 0 || u.GetMessageEventHead() == 0 || len(u.GetMessageEvents()) == 0 {
		t.Fatalf("watch update: %+v %v", u, err)
	}
	_ = syncPriv
}

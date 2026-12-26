package identity

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	inboxv1 "github.com/hermeshai/hermesh/gen/go/hermesh/inbox/v1"
)

func TestMessageCopySealOpenMachinesAndClients(t *testing.T) {
	o := newTestOwner(t)
	trust := NewTrust(o.ownerID)
	if _, err := trust.AcceptRootChain(o.chain); err != nil {
		t.Fatal(err)
	}
	dev1, _ := GenerateKey()
	dev2, _ := GenerateKey()
	sync1Priv, sync1Pub, _ := NewSyncKey()
	sync2Priv, sync2Pub, _ := NewSyncKey()
	sync3Priv, _, _ := NewSyncKey()
	recips := []SyncRecipient{
		{DeviceKeyID: KeyID(dev1.Public()), PublicKey: sync1Pub},
		{DeviceKeyID: KeyID(dev2.Public()), PublicKey: sync2Pub},
	}

	machKey, _ := GenerateKey()
	machSPKI := MarshalPublicKey(machKey.Public())
	machID := MachineID(machSPKI)
	machCert, err := Sign(&identityv1.MachineCert{
		OwnerId: o.ownerID, MachineId: machID, MachinePublicKey: machSPKI, IssuedAt: timestamppb.Now(),
	}, o.first)
	if err != nil {
		t.Fatal(err)
	}
	msg := &inboxv1.Message{
		MessageId: "msg_01arz3ndektsv4rrffq69g5fav",
		From:      &inboxv1.Address{Inbox: machID, Session: "s_src"},
		To:        &inboxv1.Address{Inbox: "m_target", Session: "s_job"},
		SentAt:    timestamppb.Now(),
		Subject:   "deploy",
		Text:      "ship the patch\nand watch the logs",
	}
	signed, err := Sign(msg, machKey)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("A"), MessageCopyInlineAttachment+8)
	small := []byte("note")
	payload, err := BuildMessageCopyPayload(msg, signed, []CopyFile{
		{Filename: "huge.bin", ContentType: "application/octet-stream", Content: big},
		{Filename: "note.txt", ContentType: "text/plain", Content: small},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload.Attachments) != 2 || !payload.Attachments[0].ContentOmitted || len(payload.Attachments[0].Content) != 0 {
		t.Fatalf("large attachment should be metadata only: %+v", payload.Attachments[0])
	}
	if payload.Attachments[0].Filename != "huge.bin" || payload.Attachments[0].SizeBytes != uint64(len(big)) || payload.Attachments[0].ContentType != "application/octet-stream" {
		t.Fatalf("large attachment metadata: %+v", payload.Attachments[0])
	}
	if payload.Attachments[1].ContentOmitted || !bytes.Equal(payload.Attachments[1].Content, small) {
		t.Fatalf("small attachment should keep bytes: %+v", payload.Attachments[1])
	}
	sealed, err := SealMessageCopy(machKey, o.ownerID, "machine", machID, payload, recips, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		id   string
		priv []byte
	}{
		{KeyID(dev1.Public()), sync1Priv},
		{KeyID(dev2.Public()), sync2Priv},
	} {
		got, err := OpenMessageCopy(trust, tc.id, tc.priv, sealed, machCert, time.Now())
		if err != nil {
			t.Fatalf("device %d: %v", i+1, err)
		}
		if got.SenderID != machID || got.Payload.GetMessage().GetText() != msg.Text || got.Payload.GetTargetSession() != "s_job" {
			t.Fatalf("device %d opened %+v", i+1, got.Payload.GetMessage())
		}
	}
	if _, err := OpenMessageCopy(trust, "d_missing", sync3Priv, sealed, machCert, time.Now()); !errorsIs(err, ErrMessageCopyNotForDevice) {
		t.Fatalf("missing key: %v", err)
	}
	// 轮换后的新同步私钥解不开旧信封，调用方应跳过并推进游标。
	rotPriv, _, _ := NewSyncKey()
	if _, err := OpenMessageCopy(trust, KeyID(dev1.Public()), rotPriv, sealed, machCert, time.Now()); err == nil {
		t.Fatal("rotated key opened an old envelope")
	}

	// AAD：改 target_inbox 后重新签名，解密必须失败（不能把密文挪到别的 inbox）。
	env := &identityv1.MessageCopyEnvelope{}
	if err := Unverified(sealed, env); err != nil {
		t.Fatal(err)
	}
	env.TargetInbox = "m_other"
	resigned, err := Sign(env, machKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMessageCopy(trust, KeyID(dev1.Public()), sync1Priv, resigned, machCert, time.Now()); err == nil {
		t.Fatal("AAD accepted a swapped target inbox")
	}
	// 丢掉一台设备的 WrappedKey 后再签名，剩下的设备也不能解密。
	env.TargetInbox = "m_target"
	env.Keys = env.Keys[:1]
	dropped, err := Sign(env, machKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMessageCopy(trust, KeyID(dev1.Public()), sync1Priv, dropped, machCert, time.Now()); err == nil {
		t.Fatal("dropping a wrapped key still decrypted")
	}

	// client grant 路径，以及用机器证书冒充 client 会被拒绝。
	client, _ := GenerateKey()
	grant := o.grant(t, o.first, client, time.Hour)
	cmsg := proto.Clone(msg).(*inboxv1.Message)
	cmsg.From = &inboxv1.Address{Inbox: ClientID(MarshalPublicKey(client.Public()))}
	csigned, err := Sign(cmsg, client)
	if err != nil {
		t.Fatal(err)
	}
	cpayload, err := BuildMessageCopyPayload(cmsg, csigned, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	csealed, err := SealMessageCopy(client, o.ownerID, "client", cmsg.From.Inbox, cpayload, recips[:1], time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenMessageCopy(trust, KeyID(dev1.Public()), sync1Priv, csealed, grant, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if opened.SenderID != cmsg.From.Inbox {
		t.Fatalf("client sender: %s", opened.SenderID)
	}
	if _, err := OpenMessageCopy(trust, KeyID(dev1.Public()), sync1Priv, csealed, machCert, time.Now()); err == nil {
		t.Fatal("machine cert verified a client envelope")
	}

	// 摘要副本：正文是前缀，附件字节被拿掉，超限附件仍标记 omitted。
	sum, err := BuildMessageCopyPayload(msg, signed, []CopyFile{{Filename: "huge.bin", Content: big}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !sum.SummaryOnly || !strings.HasPrefix(msg.Text, sum.Message.Text) || sum.Message.Text != "ship the patch" {
		t.Fatalf("summary: %+v", sum.Message)
	}
	if len(sum.Attachments[0].Content) != 0 || !sum.Attachments[0].ContentOmitted {
		t.Fatalf("summary attachment: %+v", sum.Attachments[0])
	}
}

func TestRecipientFromSyncRejectsBadRegistration(t *testing.T) {
	o := newTestOwner(t)
	trust := NewTrust(o.ownerID)
	if _, err := trust.AcceptRootChain(o.chain); err != nil {
		t.Fatal(err)
	}
	dev, _ := GenerateKey()
	cert, err := Sign(&identityv1.OwnerDeviceCert{
		OwnerId: o.ownerID, DevicePublicKey: MarshalPublicKey(dev.Public()), Label: "phone", IssuedAt: timestamppb.Now(),
	}, o.first)
	if err != nil {
		t.Fatal(err)
	}
	_, pub, _ := NewSyncKey()
	reg, err := Sign(&identityv1.SyncRegistration{
		OwnerId: o.ownerID, DevicePublicKey: MarshalPublicKey(dev.Public()), SyncPublicKey: pub, IssuedAt: timestamppb.Now(),
	}, dev)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RecipientFromSync(trust, o.ownerID, reg, cert)
	if err != nil || got.DeviceKeyID != KeyID(dev.Public()) || !bytes.Equal(got.PublicKey, pub) {
		t.Fatalf("recipient: %+v %v", got, err)
	}
	other, _ := GenerateKey()
	badCert, err := Sign(&identityv1.OwnerDeviceCert{
		OwnerId: o.ownerID, DevicePublicKey: MarshalPublicKey(other.Public()), IssuedAt: timestamppb.Now(),
	}, o.first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RecipientFromSync(trust, o.ownerID, reg, badCert); err == nil {
		t.Fatal("registration signed by a different device was accepted")
	}
}

func errorsIs(err, target error) bool {
	return err != nil && (err == target || strings.Contains(err.Error(), target.Error()))
}

package identity

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/hpke"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	inboxv1 "github.com/hermeshai/hermesh/gen/go/hermesh/inbox/v1"
)

// 任务消息抄送（Message CC）：发送端用一把随机 DEK 加密正文，再为每台可信设备
// 单独 HPKE 包裹这把 DEK。relay 只存密文。签名和 AEAD AAD 都绑定
// owner、message id、目标 inbox 和全部 WrappedKey，relay 换密文或丢掉某台
// 设备的钥匙都打不开。

const (
	// MessageCopyMaxText 是抄送正文的上限，与收件消息的 256 KiB 对齐。
	MessageCopyMaxText = 256 << 10
	// MessageCopyInlineAttachment 超过此大小的附件只保留元数据。
	MessageCopyInlineAttachment = 4096
	messageCopySummaryRunes     = 240
	maxMessageCopyPlain         = 1 << 20
)

// ErrMessageCopyNotForDevice 表示信封里没有这台设备的钥匙（新设备或已轮换）。
var ErrMessageCopyNotForDevice = errors.New("message copy not sealed for this device")

// CopyFile 是发送端手里的一个附件。超过 4 KiB 的内容不会进入抄送。
type CopyFile struct {
	Filename    string
	ContentType string
	Content     []byte
}

// CopyToMachine 为真时才抄送。只覆盖发给机器 inbox（m_…）的任务，
// 含该机器上的会话。agent 之间的消息不抄，避免扩大明文范围。
// 在线 deliverDirect 不经过 relay，因此也没有抄送和状态事件。
func CopyToMachine(inbox string) bool {
	return strings.HasPrefix(inbox, "m_")
}

// BuildMessageCopyPayload 组装抄送明文。summaryOnly 时只留主题和短前缀，
// 附件一律不带字节。正文超过 256 KiB 时截断并打上 text_truncated。
func BuildMessageCopyPayload(msg *inboxv1.Message, signed *identityv1.Signed, files []CopyFile, summaryOnly bool) (*inboxv1.MessageCopyPayload, error) {
	if msg == nil || signed == nil {
		return nil, errors.New("message copy needs a message and its signature")
	}
	shown := proto.Clone(msg).(*inboxv1.Message)
	truncated := false
	if summaryOnly {
		shown.Text = summaryPrefix(msg.GetText())
		truncated = shown.Text != msg.GetText()
	} else if len(shown.Text) > MessageCopyMaxText {
		shown.Text, truncated = truncateUTF8(shown.Text, MessageCopyMaxText)
	}
	atts := make([]*inboxv1.MessageCopyAttachment, 0, len(files))
	for _, f := range files {
		att := &inboxv1.MessageCopyAttachment{
			Filename:    f.Filename,
			SizeBytes:   uint64(len(f.Content)),
			ContentType: f.ContentType,
		}
		switch {
		case summaryOnly:
			// 摘要副本不带任何附件字节；超过 4 KiB 的仍标记为已省略。
			att.ContentOmitted = len(f.Content) > MessageCopyInlineAttachment
		case len(f.Content) > MessageCopyInlineAttachment:
			att.ContentOmitted = true
		default:
			att.Content = append([]byte(nil), f.Content...)
		}
		atts = append(atts, att)
	}
	return &inboxv1.MessageCopyPayload{
		Message:       shown,
		SignedMessage: signed,
		TargetInbox:   msg.GetTo().GetInbox(),
		TargetSession: msg.GetTo().GetSession(),
		Attachments:   atts,
		SummaryOnly:   summaryOnly,
		TextTruncated: truncated && !summaryOnly,
	}, nil
}

func summaryPrefix(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	if utf8.RuneCountInString(line) <= messageCopySummaryRunes {
		return line
	}
	i := 0
	for n := 0; n < messageCopySummaryRunes && i < len(line); n++ {
		_, w := utf8.DecodeRuneInString(line[i:])
		i += w
	}
	return line[:i]
}

func truncateUTF8(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	b := []byte(s)[:maxBytes]
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b), true
}

func messageCopyAAD(env *identityv1.MessageCopyEnvelope) []byte {
	var b bytes.Buffer
	b.WriteString("hermesh-message-copy-v1")
	writeAADPart(&b, env.GetOwnerId())
	writeAADPart(&b, env.GetMessageId())
	writeAADPart(&b, env.GetTargetInbox())
	writeAADPart(&b, env.GetSenderId())
	writeAADPart(&b, env.GetSenderKind())
	for _, k := range env.GetKeys() {
		writeAADPart(&b, k.GetDeviceKeyId())
		b.WriteByte(0)
		b.Write(k.GetHpkeKey())
	}
	return b.Bytes()
}

func writeAADPart(b *bytes.Buffer, s string) {
	b.WriteByte(0)
	b.WriteString(s)
}

func messageCopyKeyInfo(ownerID, messageID string) []byte {
	return []byte("hermesh-message-copy-key-v1\x00" + ownerID + "\x00" + messageID)
}

// SealMessageCopy 压缩并加密 payload，为每台设备包裹 DEK，再用发送端身份密钥签名。
func SealMessageCopy(signer Signer, ownerID, senderKind, senderID string, payload *inboxv1.MessageCopyPayload, recipients []SyncRecipient, expires time.Time) (*identityv1.Signed, error) {
	if payload == nil {
		return nil, errors.New("message copy has no payload")
	}
	if senderKind != "machine" && senderKind != "client" {
		return nil, errors.New("message copy sender kind must be machine or client")
	}
	if len(recipients) == 0 {
		return nil, errors.New("message copy has no recipients")
	}
	plain, err := proto.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(plain) > maxMessageCopyPlain {
		return nil, fmt.Errorf("message copy plaintext exceeds %d bytes", maxMessageCopyPlain)
	}
	var gzBuf bytes.Buffer
	gz := gzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(&gzBuf)
	_, wErr := gz.Write(plain)
	cErr := gz.Close()
	gz.Reset(io.Discard)
	gzipWriterPool.Put(gz)
	if wErr != nil {
		return nil, wErr
	}
	if cErr != nil {
		return nil, cErr
	}

	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	kem, kdf, aead := noticeSuite()
	info := messageCopyKeyInfo(ownerID, payload.GetMessage().GetMessageId())
	wrapped := make([]*identityv1.WrappedKey, 0, len(recipients))
	for _, r := range recipients {
		if r.DeviceKeyID == "" || len(r.PublicKey) != 32 {
			continue
		}
		pk, err := kem.NewPublicKey(r.PublicKey)
		if err != nil {
			continue
		}
		sealedDEK, err := hpke.Seal(pk, kdf, aead, info, dek)
		if err != nil {
			return nil, err
		}
		wrapped = append(wrapped, &identityv1.WrappedKey{DeviceKeyId: r.DeviceKeyID, HpkeKey: sealedDEK})
	}
	if len(wrapped) == 0 {
		return nil, errors.New("message copy has no valid recipients")
	}
	env := &identityv1.MessageCopyEnvelope{
		OwnerId:     ownerID,
		MessageId:   payload.GetMessage().GetMessageId(),
		SenderKind:  senderKind,
		SenderId:    senderID,
		TargetInbox: payload.GetTargetInbox(),
		Nonce:       nonce,
		Keys:        wrapped,
		CreatedAt:   timestamppb.Now(),
		ExpiresAt:   timestamppb.New(expires),
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	env.Ciphertext = gcm.Seal(nil, nonce, gzBuf.Bytes(), messageCopyAAD(env))
	return Sign(env, signer)
}

// OpenedMessageCopy 是一台可信设备解开的抄送。
type OpenedMessageCopy struct {
	Envelope *identityv1.MessageCopyEnvelope
	Payload  *inboxv1.MessageCopyPayload
	// SenderID 来自通过 Trust 校验的机器证书或 client grant。
	SenderID string
}

// OpenMessageCopy 校验发送端凭证（机器证书或 client grant）和信封签名，
// 用本机同步私钥解 DEK，并核对内部消息的签名者就是信封上的 sender_id。
func OpenMessageCopy(trust *Trust, deviceKeyID string, syncPrivateKey []byte, signed, credential *identityv1.Signed, now time.Time) (*OpenedMessageCopy, error) {
	if trust == nil {
		return nil, errors.New("message copy: no trust")
	}
	envPeek := &identityv1.MessageCopyEnvelope{}
	if err := Unverified(signed, envPeek); err != nil {
		return nil, fmt.Errorf("message copy envelope: %w", err)
	}
	senderID, pub, err := verifyCopySender(trust, envPeek.GetSenderKind(), credential, now)
	if err != nil {
		return nil, err
	}
	env := &identityv1.MessageCopyEnvelope{}
	if err := VerifyWith(signed, pub, env); err != nil {
		return nil, fmt.Errorf("message copy signature: %w", err)
	}
	if env.OwnerId != trust.ownerID || env.SenderId != senderID || env.SenderKind != envPeek.GetSenderKind() {
		return nil, errors.New("message copy owner or sender mismatch")
	}
	var sealedDEK []byte
	for _, wk := range env.Keys {
		if wk.GetDeviceKeyId() == deviceKeyID {
			sealedDEK = wk.GetHpkeKey()
			break
		}
	}
	if len(sealedDEK) == 0 {
		return nil, ErrMessageCopyNotForDevice
	}
	kem, kdf, aead := noticeSuite()
	priv, err := kem.NewPrivateKey(syncPrivateKey)
	if err != nil {
		return nil, err
	}
	dek, err := hpke.Open(priv, kdf, aead, messageCopyKeyInfo(env.OwnerId, env.MessageId), sealedDEK)
	if err != nil {
		return nil, fmt.Errorf("message copy unwrap key: %w", err)
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(env.Nonce) != gcm.NonceSize() {
		return nil, errors.New("message copy invalid nonce size")
	}
	gzBytes, err := gcm.Open(nil, env.Nonce, env.Ciphertext, messageCopyAAD(env))
	if err != nil {
		return nil, fmt.Errorf("message copy decrypt: %w", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		return nil, fmt.Errorf("message copy gzip: %w", err)
	}
	defer gz.Close()
	plain, err := io.ReadAll(io.LimitReader(gz, maxMessageCopyPlain+1))
	if err != nil {
		return nil, fmt.Errorf("message copy decompress: %w", err)
	}
	if len(plain) > maxMessageCopyPlain {
		return nil, errors.New("message copy decompressed payload exceeds limit")
	}
	payload := &inboxv1.MessageCopyPayload{}
	if err := proto.Unmarshal(plain, payload); err != nil {
		return nil, err
	}
	if err := checkCopyPayload(pub, env, payload); err != nil {
		return nil, err
	}
	return &OpenedMessageCopy{Envelope: env, Payload: payload, SenderID: senderID}, nil
}

func verifyCopySender(trust *Trust, kind string, credential *identityv1.Signed, now time.Time) (string, *ecdsa.PublicKey, error) {
	switch kind {
	case "machine":
		mc, pub, err := trust.VerifyMachineCert(credential)
		if err != nil {
			return "", nil, fmt.Errorf("message copy machine cert: %w", err)
		}
		return mc.MachineId, pub, nil
	case "client":
		g, pub, err := trust.VerifyGrant(credential, now)
		if err != nil {
			return "", nil, fmt.Errorf("message copy grant: %w", err)
		}
		return g.ClientId, pub, nil
	default:
		return "", nil, errors.New("message copy unknown sender kind")
	}
}

// checkCopyPayload 确认内部签名者与信封 sender 一致，且展示用正文只是原文的前缀。
func checkCopyPayload(pub *ecdsa.PublicKey, env *identityv1.MessageCopyEnvelope, payload *inboxv1.MessageCopyPayload) error {
	orig := &inboxv1.Message{}
	if err := VerifyWith(payload.GetSignedMessage(), pub, orig); err != nil {
		return fmt.Errorf("message copy inner signature: %w", err)
	}
	if orig.GetMessageId() != env.GetMessageId() || orig.GetFrom().GetInbox() != env.GetSenderId() {
		return errors.New("message copy inner signer does not match sender")
	}
	shown := payload.GetMessage()
	if shown.GetMessageId() != orig.GetMessageId() || shown.GetTo().GetInbox() != env.GetTargetInbox() {
		return errors.New("message copy displayed message does not match original")
	}
	if payload.GetTargetInbox() != env.GetTargetInbox() || payload.GetTargetSession() != orig.GetTo().GetSession() {
		return errors.New("message copy target does not match original")
	}
	left := proto.Clone(shown).(*inboxv1.Message)
	right := proto.Clone(orig).(*inboxv1.Message)
	left.Text, right.Text = "", ""
	if !proto.Equal(left, right) {
		return errors.New("message copy displayed fields differ from the signed message")
	}
	if !strings.HasPrefix(orig.GetText(), shown.GetText()) {
		return errors.New("message copy text is not a prefix of the signed message")
	}
	if !payload.GetSummaryOnly() && !payload.GetTextTruncated() && shown.GetText() != orig.GetText() {
		return errors.New("message copy dropped text without a truncation flag")
	}
	return nil
}

// RecipientFromSync 校验一台可信设备的设备证书，以及它用自己的设备密钥
// 签过的 SyncRegistration。机器和 CLI 在包裹 DEK 之前都走这里。
func RecipientFromSync(trust *Trust, ownerID string, registration, deviceCert *identityv1.Signed) (SyncRecipient, error) {
	if trust == nil {
		return SyncRecipient{}, errors.New("sync target: no trust")
	}
	dc, _, err := trust.VerifyDeviceCert(deviceCert)
	if err != nil {
		return SyncRecipient{}, err
	}
	reg := &identityv1.SyncRegistration{}
	pub, err := SelfSigned(registration, reg, func(r *identityv1.SyncRegistration) []byte { return r.DevicePublicKey })
	if err != nil {
		return SyncRecipient{}, err
	}
	if reg.OwnerId != ownerID || !bytes.Equal(reg.DevicePublicKey, dc.DevicePublicKey) || len(reg.SyncPublicKey) != 32 {
		return SyncRecipient{}, errors.New("sync registration rejected")
	}
	return SyncRecipient{DeviceKeyID: KeyID(pub), PublicKey: append([]byte(nil), reg.SyncPublicKey...)}, nil
}

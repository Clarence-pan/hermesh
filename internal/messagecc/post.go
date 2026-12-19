// Package messagecc 在消息已经交给邮局之后，尽力把一份零知识抄送写给可信设备。
// 抄送失败、配额只接受摘要、或旧 relay 返回 Unimplemented，都不能让发送本身失败。
// 在线 deliverDirect 不经过邮局，因此不会调用这里，也就没有 relay 抄送和状态事件。
package messagecc

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	inboxv1 "github.com/hermeshai/hermesh/gen/go/hermesh/inbox/v1"
	relayv1 "github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1"
	"github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1/relayv1connect"
	"github.com/hermeshai/hermesh/pkg/identity"
)

// Post seals one copy for the trusted devices and appends it. It returns
// only after giving up; the caller must ignore the error for delivery.
func Post(ctx context.Context, ms relayv1connect.MessageServiceClient, signer identity.Signer, ownerID, kind, senderID string, cred *identityv1.Signed, msg *inboxv1.Message, signed *identityv1.Signed, files []identity.CopyFile, recips []identity.SyncRecipient) {
	if ms == nil || !identity.CopyToMachine(msg.GetTo().GetInbox()) || len(recips) == 0 || cred == nil {
		return
	}
	err := appendCopy(ctx, ms, signer, ownerID, kind, senderID, cred, msg, signed, files, recips, false)
	if needsSummary(err) {
		err = appendCopy(ctx, ms, signer, ownerID, kind, senderID, cred, msg, signed, files, recips, true)
	}
	if err == nil || connect.CodeOf(err) == connect.CodeUnimplemented {
		return
	}
	if needsSummary(err) {
		slog.Warn("message copy skipped, pending quota is full", "id", msg.GetMessageId())
		return
	}
	slog.Warn("message copy not stored", "id", msg.GetMessageId(), "err", err)
}

func appendCopy(ctx context.Context, ms relayv1connect.MessageServiceClient, signer identity.Signer, ownerID, kind, senderID string, cred *identityv1.Signed, msg *inboxv1.Message, signed *identityv1.Signed, files []identity.CopyFile, recips []identity.SyncRecipient, summary bool) error {
	payload, err := identity.BuildMessageCopyPayload(msg, signed, files, summary)
	if err != nil {
		return err
	}
	env, err := identity.SealMessageCopy(signer, ownerID, kind, senderID, payload, recips, time.Now().Add(30*24*time.Hour))
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err = ms.AppendMessageCopy(cctx, &relayv1.AppendMessageCopyRequest{Envelope: env, SenderCredential: cred})
	return err
}

func needsSummary(err error) bool {
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "message_copy_summary_only") || strings.Contains(msg, "message copy envelope too large")
}

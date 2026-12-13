package relay

import (
	"bytes"
	"context"
	"net"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hermeshai/hermesh/gen/go/hermesh/identity/v1"
	relayv1 "github.com/hermeshai/hermesh/gen/go/hermesh/relay/v1"
	"github.com/hermeshai/hermesh/pkg/identity"
)

// Sharing a session with another person (docs/collaboration.md §4.5).
//
// Peers of different owners never see or reach each other, except under a
// share: a Share one owner signed for another, on one machine. While it
// stands, the other owner's trusted devices get a tunnel to that machine,
// and are told the machine exists. The relay judges neither: the machine
// verifies the share and the visitor end to end, and the visitor the
// machine. What the relay adds is the rendezvous, and telling the machine
// which shares stand and each visitor's root chain as it changes.

// ShareStore keeps what owners share with one another: a Backend that has
// it lets them. A relay of one owner has none.
type ShareStore interface {
	// PutShare stores sh only if its version is newer than the stored one,
	// with the request it answered (nil: the one stored with it stays).
	PutShare(sh *identityv1.Share, signed, request *identityv1.Signed) error
	DeleteShare(sharerID, shareID string) error
	// SharesBy is what an owner shares, SharesWith what is shared with one.
	SharesBy(sharerID string) ([]StoredShare, error)
	SharesWith(granteeID string) ([]StoredShare, error)

	// PutShareRequest stores a request, in place of one for the same offer.
	PutShareRequest(r *ShareRequest) error
	// ShareRequests is the unexpired requests waiting for sharerID, oldest first.
	ShareRequests(sharerID string, now time.Time) ([]*ShareRequest, error)
	DeleteShareRequest(sharerID, offerID string) error
	// DeleteShareRequestsOf deletes the requests an owner made or was sent.
	DeleteShareRequestsOf(ownerID string) error
	PurgeShareRequests(now time.Time) error
}

// StoredShare is a signed Share, and the signed ShareRequest it answered
// (nil for none).
type StoredShare struct {
	Share, Request *identityv1.Signed
}

// ShareRequest is a request waiting for its sharer's answer.
type ShareRequest struct {
	SharerID, OfferID, RequesterID string
	// Request is the requester's signed identityv1.ShareRequest.
	Request   *identityv1.Signed
	ExpiresAt time.Time
}

const (
	// ShareRequestTTL is how long a request waits for its sharer.
	ShareRequestTTL = 7 * 24 * time.Hour
	// maxShareRequests bounds the requests waiting for one sharer: who
	// asks is not checked here (only the sharer's device knows the invite).
	maxShareRequests = 20
	// shareRequestsPerMinute bounds the requests one owner makes.
	shareRequestsPerMinute = 10
)

// EventShares: what an owner shares changed, or the root chain of someone
// it shares with.
const EventShares EventKind = "shares"

// visitorTunnel is a tunnel to a machine of another owner, under a share.
type visitorTunnel struct {
	visitor, machine string
	conn             net.Conn
}

func (s *Server) shareStore() ShareStore {
	ss, _ := s.store.(ShareStore)
	return ss
}

// sharesBy is what t's owner shares that still stands.
func (s *Server) sharesBy(t *tenant) ([]*identityv1.Share, []*identityv1.Signed, error) {
	ss := s.shareStore()
	if ss == nil {
		return nil, nil, nil
	}
	all, err := ss.SharesBy(t.ownerID)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	rev := t.revocations
	s.mu.Unlock()
	var shares []*identityv1.Share
	var signed []*identityv1.Signed
	for _, st := range all {
		sh := &identityv1.Share{}
		if identity.Unverified(st.Share, sh) != nil || sh.OwnerId != t.ownerID || identity.ShareRevoked(rev, sh) != nil {
			continue
		}
		if sh.ExpiresAt != nil && time.Now().After(sh.ExpiresAt.AsTime()) {
			continue
		}
		shares, signed = append(shares, sh), append(signed, st.Share)
	}
	return shares, signed, nil
}

// sharedMachine reports whether a share of t's owner with visitorID stands
// on machineID.
func (s *Server) sharedMachine(t *tenant, visitorID, machineID string) bool {
	shares, _, err := s.sharesBy(t)
	if err != nil {
		s.log.Warn("reading an owner's shares", "owner", t.ownerID, "err", err)
		return false
	}
	return slices.ContainsFunc(shares, func(sh *identityv1.Share) bool {
		return sh.GetPersonOwnerId() == visitorID && sh.MachineId == machineID
	})
}

// machineShares is what a machine is told of the shares on it: the shares,
// and the root chain of each person they are with as the relay has it. The
// machine verifies both.
func (s *Server) machineShares(t *tenant, machineID string) *relayv1.MachineShares {
	shares, signed, err := s.sharesBy(t)
	if err != nil {
		s.log.Warn("listing shares for a machine", "owner", t.ownerID, "machine", machineID, "err", err)
		return nil
	}
	out := &relayv1.MachineShares{}
	seen := map[string]bool{}
	for i, sh := range shares {
		if sh.MachineId != machineID {
			continue
		}
		out.Shares = append(out.Shares, signed[i])
		if id := sh.GetPersonOwnerId(); id != "" && !seen[id] {
			seen[id] = true
			if rc, err := s.store.RootChain(id); err == nil && rc != nil {
				out.VisitorChains = append(out.VisitorChains, rc)
			}
		}
	}
	return out
}

// sharesChanged acts, on this node, on a change to what t's owner shares
// or to a visitor's root chain: its machines here are told, the tunnels of
// shares that are gone close, and its devices' lists are sent again.
func (s *Server) sharesChanged(t *tenant) {
	if s.shareStore() == nil {
		return
	}
	shares, _, err := s.sharesBy(t)
	if err != nil {
		s.log.Warn("reading an owner's shares", "owner", t.ownerID, "err", err)
		return
	}
	with := map[string]bool{}
	for _, sh := range shares {
		with[sh.GetPersonOwnerId()] = true
	}
	s.mu.Lock()
	t.sharedWith = with
	var ids []string
	for id, set := range t.watchers {
		if len(set) > 0 {
			ids = append(ids, id)
		}
	}
	var stale []*visitorTunnel
	for v := range t.visitors {
		if !slices.ContainsFunc(shares, func(sh *identityv1.Share) bool {
			return sh.GetPersonOwnerId() == v.visitor && sh.MachineId == v.machine
		}) {
			stale = append(stale, v)
		}
	}
	s.wakeOwnerLocked(t)
	s.mu.Unlock()
	for _, v := range stale {
		s.log.Info("closing a visitor's tunnel", "owner", t.ownerID, "visitor", v.visitor, "machine", v.machine)
		v.conn.Close()
	}
	for _, id := range ids {
		ms := s.machineShares(t, id)
		if ms == nil {
			continue
		}
		u := &relayv1.MachineUpdate{Update: &relayv1.MachineUpdate_Shares{Shares: ms}}
		s.mu.Lock()
		for q := range t.watchers[id] {
			q.put(u)
		}
		s.mu.Unlock()
	}
}

// sharesChangedEverywhere is sharesChanged on every node.
func (s *Server) sharesChangedEverywhere(t *tenant) {
	s.sharesChanged(t)
	s.publish(t.ownerID, Event{Kind: EventShares})
}

// visitorChanged tells the machines shared with an owner of that owner's
// longer root chain: a device it removed is no visitor any more.
func (s *Server) visitorChanged(visitorID string) {
	ss := s.shareStore()
	if ss == nil {
		return
	}
	with, err := ss.SharesWith(visitorID)
	if err != nil {
		s.log.Warn("reading what is shared with an owner", "owner", visitorID, "err", err)
		return
	}
	done := map[string]bool{}
	for _, st := range with {
		sh := &identityv1.Share{}
		if identity.Unverified(st.Share, sh) != nil || done[sh.OwnerId] {
			continue
		}
		done[sh.OwnerId] = true
		s.mu.Lock()
		t := s.tenants[sh.OwnerId]
		s.mu.Unlock()
		if t != nil {
			s.sharesChanged(t)
		}
		s.publish(sh.OwnerId, Event{Kind: EventShares})
	}
}

// wakeSharedWith wakes the devices of those t's owner shares with: a
// machine of it came or went.
func (s *Server) wakeSharedWith(t *tenant) {
	s.mu.Lock()
	ids := make([]string, 0, len(t.sharedWith))
	for id := range t.sharedWith {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.wakeOwnerID(id)
	}
}

// sharesOnRemovedMachines is t's shares on the machines cur removes: a
// share goes with its machine.
func (s *Server) sharesOnRemovedMachines(t *tenant, cur *identityv1.RevocationList) []string {
	ss := s.shareStore()
	if ss == nil || len(cur.RevokedMachineIds) == 0 {
		return nil
	}
	all, err := ss.SharesBy(t.ownerID)
	if err != nil {
		return nil
	}
	removed := setOf(cur.RevokedMachineIds)
	var ids []string
	for _, st := range all {
		sh := &identityv1.Share{}
		if identity.Unverified(st.Share, sh) == nil && removed[sh.MachineId] {
			ids = append(ids, sh.ShareId)
		}
	}
	return ids
}

// forgetRevokedShares deletes t's shares that cur revokes, and wakes the
// people they were with, and those the owner still shares with (who saw
// them among the people watching).
func (s *Server) forgetRevokedShares(t *tenant, cur *identityv1.RevocationList) {
	ss := s.shareStore()
	if ss == nil {
		return
	}
	all, err := ss.SharesBy(t.ownerID)
	if err != nil {
		s.log.Warn("reading an owner's shares", "owner", t.ownerID, "err", err)
		return
	}
	gone := false
	for _, st := range all {
		sh := &identityv1.Share{}
		if identity.Unverified(st.Share, sh) != nil || identity.ShareRevoked(cur, sh) == nil {
			continue
		}
		if err := ss.DeleteShare(t.ownerID, sh.ShareId); err != nil {
			s.log.Warn("forgetting a revoked share", "owner", t.ownerID, "share", sh.ShareId, "err", err)
		}
		gone = true
	}
	if gone {
		s.wakeSharedWith(t)
	}
}

// dropShares ends every share an owner had a part in, now that the owner
// is gone (forgotten or erased): those made with it are revoked, by their
// sharers' revocation lists (revoking only lowers permissions); those it
// made, and the requests either way, go with it; and the people concerned
// are told. The store's shares and requests are the relay's to delete: a
// backend that deletes an owner leaves them to this.
func (s *Server) dropShares(ownerID string) {
	ss := s.shareStore()
	if ss == nil {
		return
	}
	with, err := ss.SharesWith(ownerID)
	if err != nil {
		s.log.Warn("reading what is shared with an owner", "owner", ownerID, "err", err)
	}
	bySharer := map[string][]string{}
	for _, st := range with {
		sh := &identityv1.Share{}
		if identity.Unverified(st.Share, sh) == nil {
			bySharer[sh.OwnerId] = append(bySharer[sh.OwnerId], sh.ShareId)
		}
	}
	for sharer, ids := range bySharer {
		if t, err := s.loadTenant(sharer); err == nil && t != nil {
			if err := s.applyRevocations(t, &identityv1.RevocationList{RevokedShareIds: ids}); err != nil {
				s.log.Warn("revoking the shares with a forgotten owner", "owner", sharer, "err", err)
			}
		}
	}
	by, err := ss.SharesBy(ownerID)
	if err != nil {
		s.log.Warn("reading an owner's shares", "owner", ownerID, "err", err)
	}
	told := map[string]bool{}
	for _, st := range by {
		sh := &identityv1.Share{}
		if identity.Unverified(st.Share, sh) != nil {
			continue
		}
		if err := ss.DeleteShare(ownerID, sh.ShareId); err != nil {
			s.log.Warn("forgetting a forgotten owner's share", "owner", ownerID, "share", sh.ShareId, "err", err)
		}
		told[sh.GetPersonOwnerId()] = true
	}
	if err := ss.DeleteShareRequestsOf(ownerID); err != nil {
		s.log.Warn("forgetting a forgotten owner's share requests", "owner", ownerID, "err", err)
	}
	for id := range told {
		s.wakeOwnerID(id)
	}
}

// ---------------------------------------------------------------------------
// Tunnels.

// visitorTunnel serves a tunnel a trusted device of one owner asks for to a
// machine of another: only while a share of that machine with its owner
// stands.
func (s *Server) visitorTunnel(p *peer, st net.Conn, sharerID, machineID string) {
	if s.shareStore() == nil {
		return
	}
	t, err := s.loadTenant(sharerID)
	if err != nil || t == nil || !s.sharedMachine(t, p.t.ownerID, machineID) {
		return
	}
	s.mu.Lock()
	machine := t.machines[machineID]
	s.mu.Unlock()
	if machine == nil {
		if s.cluster != nil {
			s.forwardTunnel(st, &ClusterTunnel{OwnerID: sharerID, MachineID: machineID, Role: relayv1.Role_ROLE_VISITOR, SubjectID: p.t.ownerID})
		}
		return
	}
	s.spliceVisitor(t, st, machine, machineID, p.t.ownerID, p.remote)
}

// spliceVisitor splices a visitor's stream with the machine, and keeps it
// to close when the share ends.
func (s *Server) spliceVisitor(t *tenant, st net.Conn, machine *peer, machineID, visitorID, remote string) {
	v := &visitorTunnel{visitor: visitorID, machine: machineID, conn: st}
	s.mu.Lock()
	t.visitors[v] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(t.visitors, v)
		s.mu.Unlock()
	}()
	s.store.LogConnection(t.ownerID, int(relayv1.Role_ROLE_VISITOR), visitorID, remote, "tunnel "+machineID)
	s.spliceToMachine(st, machine, machineID, relayv1.Role_ROLE_VISITOR, visitorID)
}

// ---------------------------------------------------------------------------
// The owner's calls.

// person is how this relay's operator knows an owner.
func (s *Server) person(ownerID string, full bool) *relayv1.Person {
	p := &relayv1.Person{OwnerId: ownerID}
	if s.cfg.AccountName != nil {
		p.Name = s.cfg.AccountName(ownerID)
	}
	if s.cfg.AccountAvatar != nil {
		p.AvatarUrl = s.cfg.AccountAvatar(ownerID)
	}
	if !full {
		return p
	}
	if s.cfg.AccountHint != nil {
		p.AccountHint = s.cfg.AccountHint(ownerID)
	}
	if s.cfg.AccountProvider != nil {
		p.Provider = s.cfg.AccountProvider(ownerID)
	}
	return p
}

var errNoSharing = errf(connect.CodeUnimplemented, "this relay serves one owner: there is nobody to share with")

func (o *ownerControl) RequestShare(ctx context.Context, req *relayv1.RequestShareRequest) (*relayv1.RequestShareResponse, error) {
	s, p := o.s, peerFrom(ctx)
	ss := s.shareStore()
	if ss == nil {
		return nil, errNoSharing
	}
	r, err := identity.VerifyShareRequest(req.Request)
	if err != nil {
		return nil, errf(connect.CodeInvalidArgument, err.Error())
	}
	// By the caller, and by the device that is calling.
	if r.RequesterOwnerId != p.t.ownerID || req.Request.SignerKeyId != identity.KeyID(p.subject.PublicKey) {
		return nil, errf(connect.CodePermissionDenied, "share request: not this device's")
	}
	if !s.shareLimit.Allow(p.t.ownerID) {
		return nil, errf(connect.CodeResourceExhausted, "too many share requests; try again in a minute")
	}
	sharer, err := s.loadTenant(r.SharerOwnerId)
	if err != nil {
		return nil, err
	}
	if sharer == nil {
		// The link is of another center, or its owner is gone.
		return nil, errf(connect.CodeNotFound, "the person who made this link is not at this center")
	}
	now := time.Now()
	ss.PurgeShareRequests(now)
	waiting, err := ss.ShareRequests(sharer.ownerID, now)
	if err != nil {
		return nil, err
	}
	again := slices.ContainsFunc(waiting, func(w *ShareRequest) bool { return w.OfferID == r.OfferId })
	if !again && len(waiting) >= maxShareRequests {
		return nil, errf(connect.CodeResourceExhausted, "too many requests are waiting for this person; ask them to open Hermesh")
	}
	if err := ss.PutShareRequest(&ShareRequest{SharerID: sharer.ownerID, OfferID: r.OfferId, RequesterID: p.t.ownerID,
		Request: req.Request, ExpiresAt: now.Add(ShareRequestTTL)}); err != nil {
		return nil, err
	}
	s.wakeOwnerID(sharer.ownerID)
	return &relayv1.RequestShareResponse{}, nil
}

func (o *ownerControl) PublishShare(ctx context.Context, req *relayv1.PublishShareRequest) (*relayv1.PublishShareResponse, error) {
	s, t := o.s, peerFrom(ctx).t
	ss := s.shareStore()
	if ss == nil {
		return nil, errNoSharing
	}
	sh, err := t.trust.VerifyShare(req.Share, time.Now())
	if err != nil {
		return nil, errf(connect.CodeInvalidArgument, err.Error())
	}
	s.mu.Lock()
	rev := t.revocations
	s.mu.Unlock()
	if err := identity.ShareRevoked(rev, sh); err != nil {
		return nil, errf(connect.CodeFailedPrecondition, err.Error())
	}
	certs, err := s.store.MachineCerts(t.ownerID)
	if err != nil {
		return nil, err
	}
	if certs[sh.MachineId] == nil {
		return nil, errf(connect.CodeFailedPrecondition, "share: not a machine of this owner")
	}
	with := sh.GetPersonOwnerId()
	if with == "" {
		return nil, errf(connect.CodeInvalidArgument, "share: not with a person")
	}
	if other, err := s.loadTenant(with); err != nil {
		return nil, err
	} else if other == nil {
		return nil, errf(connect.CodeFailedPrecondition, "share: that person is not at this center any more")
	}
	// The request it answers is kept with it, for the other person's devices.
	var asked *identityv1.Signed
	if req.OfferId != "" {
		waiting, err := ss.ShareRequests(t.ownerID, time.Now())
		if err != nil {
			return nil, err
		}
		for _, w := range waiting {
			if w.OfferID == req.OfferId {
				if w.RequesterID != with {
					return nil, errf(connect.CodeInvalidArgument, "share: not with the person who asked")
				}
				asked = w.Request
			}
		}
	}
	if err := ss.PutShare(sh, req.Share, asked); err != nil {
		return nil, err
	}
	if req.OfferId != "" {
		if err := ss.DeleteShareRequest(t.ownerID, req.OfferId); err != nil {
			return nil, err
		}
	}
	s.sharesChangedEverywhere(t)
	// The person it is with, and those the same session is shared with,
	// who see one another.
	s.wakeSharedWith(t)
	return &relayv1.PublishShareResponse{}, nil
}

func (o *ownerControl) DeclineShareRequest(ctx context.Context, req *relayv1.DeclineShareRequestRequest) (*relayv1.DeclineShareRequestResponse, error) {
	s, t := o.s, peerFrom(ctx).t
	ss := s.shareStore()
	if ss == nil {
		return nil, errNoSharing
	}
	if err := ss.DeleteShareRequest(t.ownerID, req.OfferId); err != nil {
		return nil, err
	}
	s.wakeOwnerID(t.ownerID)
	return &relayv1.DeclineShareRequestResponse{}, nil
}

func (o *ownerControl) ListShares(ctx context.Context, _ *relayv1.ListSharesRequest) (*relayv1.ListSharesResponse, error) {
	if o.s.shareStore() == nil {
		return nil, errNoSharing
	}
	return o.s.listShares(peerFrom(ctx).t)
}

// listShares is what t's owner shares, and the requests waiting for it.
func (s *Server) listShares(t *tenant) (*relayv1.ListSharesResponse, error) {
	shares, signed, err := s.sharesBy(t)
	if err != nil {
		return nil, err
	}
	out := &relayv1.ListSharesResponse{}
	for i, sh := range shares {
		out.Shares = append(out.Shares, &relayv1.ShareEntry{Share: signed[i], Person: s.person(sh.GetPersonOwnerId(), false)})
	}
	waiting, err := s.shareStore().ShareRequests(t.ownerID, time.Now())
	if err != nil {
		return nil, err
	}
	for _, w := range waiting {
		out.Requests = append(out.Requests, &relayv1.PendingShareRequest{Request: w.Request, Requester: s.person(w.RequesterID, true), ExpiresAt: timestamppb.New(w.ExpiresAt)})
	}
	// In a set order, so an unchanged list compares equal.
	slices.SortFunc(out.Shares, func(a, b *relayv1.ShareEntry) int { return bytes.Compare(a.Share.GetBody(), b.Share.GetBody()) })
	slices.SortFunc(out.Requests, func(a, b *relayv1.PendingShareRequest) int {
		return bytes.Compare(a.Request.GetBody(), b.Request.GetBody())
	})
	return out, nil
}

func (o *ownerControl) ListSharedWithMe(ctx context.Context, _ *relayv1.ListSharedWithMeRequest) (*relayv1.ListSharedWithMeResponse, error) {
	if o.s.shareStore() == nil {
		return nil, errNoSharing
	}
	return o.s.listSharedWith(peerFrom(ctx).t.ownerID)
}

// listSharedWith is what others share with an owner that still stands.
func (s *Server) listSharedWith(ownerID string) (*relayv1.ListSharedWithMeResponse, error) {
	with, err := s.shareStore().SharesWith(ownerID)
	if err != nil {
		return nil, err
	}
	out := &relayv1.ListSharedWithMeResponse{}
	type sharerLists struct {
		t        *tenant
		shares   []*identityv1.Share
		machines map[string]*relayv1.MachineEntry
	}
	sharers := map[string]*sharerLists{}
	for _, st := range with {
		sg := st.Share
		sh := &identityv1.Share{}
		if identity.Unverified(sg, sh) != nil || sh.GetPersonOwnerId() != ownerID {
			continue
		}
		l := sharers[sh.OwnerId]
		if l == nil {
			l = &sharerLists{machines: map[string]*relayv1.MachineEntry{}}
			sharers[sh.OwnerId] = l
			if l.t, err = s.loadTenant(sh.OwnerId); err != nil {
				return nil, err
			}
			if l.t != nil {
				if l.shares, _, err = s.sharesBy(l.t); err != nil {
					return nil, err
				}
				entries, err := s.machineEntries(l.t, nil, false)
				if err != nil {
					return nil, err
				}
				for _, e := range entries {
					mc := &identityv1.MachineCert{}
					if identity.Unverified(e.MachineCert, mc) == nil {
						l.machines[mc.MachineId] = e
					}
				}
			}
		}
		// Only what its sharer still shares: a revoked one may linger a moment.
		if l.t == nil || !slices.ContainsFunc(l.shares, func(o *identityv1.Share) bool { return o.ShareId == sh.ShareId && o.Version == sh.Version }) {
			continue
		}
		e := &relayv1.SharedWithMe{Share: sg, Request: st.Request, SharerChain: l.t.trust.RootChain(), Sharer: s.person(sh.OwnerId, false)}
		if m := l.machines[sh.MachineId]; m != nil {
			e.MachineCert, e.MachineName, e.Online = m.MachineCert, m.Name, m.Online
		}
		for _, o := range l.shares {
			if id := o.GetPersonOwnerId(); id != ownerID && o.MachineId == sh.MachineId && o.GetSessionId() == sh.GetSessionId() && sh.GetSessionId() != "" &&
				!slices.ContainsFunc(e.Others, func(p *relayv1.Person) bool { return p.OwnerId == id }) {
				e.Others = append(e.Others, s.person(id, false))
			}
		}
		slices.SortFunc(e.Others, func(a, b *relayv1.Person) int { return bytes.Compare([]byte(a.OwnerId), []byte(b.OwnerId)) })
		out.Shares = append(out.Shares, e)
	}
	slices.SortFunc(out.Shares, func(a, b *relayv1.SharedWithMe) int { return bytes.Compare(a.Share.GetBody(), b.Share.GetBody()) })
	return out, nil
}

func (o *ownerControl) DropShare(ctx context.Context, req *relayv1.DropShareRequest) (*relayv1.DropShareResponse, error) {
	s, me := o.s, peerFrom(ctx).t.ownerID
	if s.shareStore() == nil {
		return nil, errNoSharing
	}
	t, err := s.loadTenant(req.SharerOwnerId)
	if err != nil {
		return nil, err
	}
	if t != nil {
		shares, _, err := s.sharesBy(t)
		if err != nil {
			return nil, err
		}
		// Only a share with the caller: leaving it lowers nobody else's permissions.
		if slices.ContainsFunc(shares, func(sh *identityv1.Share) bool { return sh.ShareId == req.ShareId && sh.GetPersonOwnerId() == me }) {
			if err := s.applyRevocations(t, &identityv1.RevocationList{RevokedShareIds: []string{req.ShareId}}); err != nil {
				return nil, err
			}
		}
	}
	return &relayv1.DropShareResponse{}, nil
}

func (o *ownerControl) SetAccountName(ctx context.Context, req *relayv1.SetAccountNameRequest) (*relayv1.SetAccountNameResponse, error) {
	if o.s.cfg.SetAccountName == nil {
		return nil, errf(connect.CodeUnimplemented, "this relay has no accounts")
	}
	name, err := o.s.cfg.SetAccountName(peerFrom(ctx).t.ownerID, req.Name)
	if err != nil {
		return nil, err
	}
	return &relayv1.SetAccountNameResponse{Name: name}, nil
}

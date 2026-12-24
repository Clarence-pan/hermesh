package machine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	machinev1 "github.com/hermeshai/hermesh/gen/go/hermesh/machine/v1"
	"github.com/hermeshai/hermesh/internal/herreflect"
)

// herHome 是这台机器上 Her 的数据目录：HER_HOME，否则 ~/.her。Her 关掉后日志仍在。
func (n *Machine) herHome() string {
	if n.her != nil {
		return n.her.Home()
	}
	if v := os.Getenv("HER_HOME"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".her")
}

func (n *Machine) ScanHerSessions(_ context.Context, req *machinev1.ScanHerSessionsRequest) (*machinev1.ScanHerSessionsResponse, error) {
	opt := herreflect.Options{
		MaxSessions:     int(req.GetMaxSessions()),
		MaxExcerptBytes: int(req.GetMaxExcerptBytes()),
	}
	if req.GetSince() != nil {
		opt.Since = req.GetSince().AsTime()
	}
	if req.GetUntil() != nil {
		opt.Until = req.GetUntil().AsTime()
	}
	got, err := herreflect.Scan(n.herHome(), opt)
	if err != nil {
		return nil, err
	}
	w, _ := herreflect.LoadWatermark(n.cfg.DataDir)
	res := &machinev1.ScanHerSessionsResponse{
		HerHome:      got.HerHome,
		SessionCount: int32(len(got.Sessions)),
		ScannedFiles: int32(got.ScannedFiles),
		Truncated:    got.Truncated,
	}
	if !w.LastScanAt.IsZero() {
		res.LastScanAt = timestamppb.New(w.LastScanAt)
	}
	for _, s := range got.Sessions {
		ex := &machinev1.HerSessionExcerpt{
			Id:           s.ID,
			Path:         s.Path,
			Title:        s.Title,
			Cwd:          s.Cwd,
			Bot:          s.Bot,
			MessageCount: int32(s.MessageCount),
			ToolFailures: int32(s.ToolFailures),
			Approvals:    int32(s.Approvals),
			Excerpt:      s.Excerpt,
		}
		if !s.StartedAt.IsZero() {
			ex.StartedAt = timestamppb.New(s.StartedAt)
		}
		if !s.UpdatedAt.IsZero() {
			ex.UpdatedAt = timestamppb.New(s.UpdatedAt)
		}
		res.Sessions = append(res.Sessions, ex)
	}
	return res, nil
}

func (n *Machine) HerReflectionWatermark() (*machinev1.GetHerReflectionWatermarkResponse, error) {
	w, err := herreflect.LoadWatermark(n.cfg.DataDir)
	if err != nil {
		return nil, err
	}
	res := &machinev1.GetHerReflectionWatermarkResponse{LastSessionCount: int32(w.LastSessionCount)}
	if !w.LastScanAt.IsZero() {
		res.LastScanAt = timestamppb.New(w.LastScanAt)
	}
	return res, nil
}

func (n *Machine) SetHerReflectionWatermark(at time.Time, count int) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return herreflect.SaveWatermark(n.cfg.DataDir, herreflect.Watermark{LastScanAt: at.UTC(), LastSessionCount: count})
}

func (n *Machine) HerBin() string { return n.cfg.HerBin }

func (s *adminService) ScanHerSessions(ctx context.Context, req *machinev1.ScanHerSessionsRequest) (*machinev1.ScanHerSessionsResponse, error) {
	if principalFrom(ctx).Kind != PrincipalOwner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("owner only"))
	}
	return s.n.ScanHerSessions(ctx, req)
}

func (s *adminService) GetHerReflectionWatermark(ctx context.Context, _ *machinev1.GetHerReflectionWatermarkRequest) (*machinev1.GetHerReflectionWatermarkResponse, error) {
	if principalFrom(ctx).Kind != PrincipalOwner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("owner only"))
	}
	return s.n.HerReflectionWatermark()
}

func (s *adminService) SetHerReflectionWatermark(ctx context.Context, req *machinev1.SetHerReflectionWatermarkRequest) (*machinev1.SetHerReflectionWatermarkResponse, error) {
	if principalFrom(ctx).Kind != PrincipalOwner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("owner only"))
	}
	at := time.Now().UTC()
	if req.GetLastScanAt() != nil {
		at = req.GetLastScanAt().AsTime()
	}
	if err := s.n.SetHerReflectionWatermark(at, int(req.GetLastSessionCount())); err != nil {
		return nil, err
	}
	return &machinev1.SetHerReflectionWatermarkResponse{}, nil
}

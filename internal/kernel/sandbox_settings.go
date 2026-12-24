package kernel

import (
	"context"

	sessionv1 "github.com/hermeshai/hermesh/gen/go/hermesh/session/v1"
	"github.com/hermeshai/hermesh/internal/sandbox"
)

func sandboxSettingsFrom(cfg sandbox.Config) *sessionv1.SandboxSettings {
	out := &sessionv1.SandboxSettings{
		Enabled:              cfg.Enabled,
		AllowUnsandboxedExec: cfg.AllowUnsandboxedExec,
		Supported:            sandbox.Supported(),
		ConfigPath:           sandbox.ConfigPath(),
	}
	for _, r := range cfg.Rules {
		out.Rules = append(out.Rules, &sessionv1.SandboxRule{Path: r.Path, Match: r.Match, Deny: r.Deny})
	}
	return out
}

func sandboxConfigFrom(in *sessionv1.SandboxSettings) sandbox.Config {
	cfg := sandbox.Defaults()
	if in == nil {
		return cfg
	}
	cfg.Enabled = in.GetEnabled()
	cfg.AllowUnsandboxedExec = in.GetAllowUnsandboxedExec()
	for _, r := range in.GetRules() {
		cfg.Rules = append(cfg.Rules, sandbox.Rule{Path: r.GetPath(), Match: r.GetMatch(), Deny: r.GetDeny()})
	}
	return cfg
}

// GetSandboxSettings 读 hermeshd.toml 的 [sandbox]。
func (e *Engine) GetSandboxSettings() (*sessionv1.SandboxSettings, error) {
	cfg, err := sandbox.Load(sandbox.ConfigPath())
	if err != nil {
		return nil, err
	}
	return sandboxSettingsFrom(cfg), nil
}

// SetSandboxSettings 写回同一份 toml，并让后续进程启动读到新规则。
func (e *Engine) SetSandboxSettings(in *sessionv1.SandboxSettings) (*sessionv1.SandboxSettings, error) {
	cfg := sandboxConfigFrom(in)
	if err := sandbox.Save(sandbox.ConfigPath(), cfg); err != nil {
		return nil, err
	}
	sandbox.Invalidate()
	return e.GetSandboxSettings()
}

// PreviewSandboxProfile 返回展开 ~ 之后的 Seatbelt profile 原文。
func (e *Engine) PreviewSandboxProfile() (*sessionv1.PreviewSandboxProfileResponse, error) {
	cfg, err := sandbox.Load(sandbox.ConfigPath())
	if err != nil {
		return nil, err
	}
	profile, err := sandbox.GenerateProfile(cfg, "")
	if err != nil {
		return nil, err
	}
	return &sessionv1.PreviewSandboxProfileResponse{Profile: profile, Supported: sandbox.Supported()}, nil
}

// TestSandboxPath 用当前规则生成 profile，并真正调用 sandbox-exec 探测。
func (e *Engine) TestSandboxPath(ctx context.Context, path, op string) (*sessionv1.TestSandboxPathResponse, error) {
	cfg, err := sandbox.Load(sandbox.ConfigPath())
	if err != nil {
		return nil, err
	}
	got, err := sandbox.CheckPath(ctx, cfg, path, op)
	if err != nil {
		return nil, err
	}
	return &sessionv1.TestSandboxPathResponse{
		Supported:    got.Supported,
		Allowed:      got.Allowed,
		Denied:       got.Denied,
		ExitCode:     int32(got.ExitCode),
		Detail:       got.Detail,
		ExpandedPath: got.ExpandedPath,
		Op:           got.Op,
	}, nil
}

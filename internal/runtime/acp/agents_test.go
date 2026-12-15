package acp

import "testing"

// 官方 pi 没有 ACP 模式，启动命令必须是适配器 pi-acp，而不是 pi --mode acp。
func TestPiAgentLaunchesACPAdapter(t *testing.T) {
	a, ok := AgentByName("pi")
	if !ok {
		t.Fatal("pi is not a known ACP agent")
	}
	if a.Command != "pi-acp" || len(a.Args) != 0 {
		t.Fatalf("pi launch = %q %q, want pi-acp with no args", a.Command, a.Args)
	}
}

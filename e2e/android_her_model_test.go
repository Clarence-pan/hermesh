package e2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hermeshai/hermesh/internal/connaddr"
)

// TestAndroidHerModel runs the Model page of the Android app, against a real owner Mac whose machine runs the real
// her: her sub-agents follow the main conversation until a model is chosen for them, then have a thinking level of
// their own, her own model staying, and follow again. Each row shows what her says back.
//
// It wipes the app's data on the emulator it runs on, as TestAndroid does, and runs when HERMESH_ANDROID_E2E is set.
//
//	HERMESH_ANDROID_E2E=1 HERMESH_ANDROID_SERIAL=emulator-5556 HERMESH_ANDROID_PIN=1234 go test ./e2e -run TestAndroidHerModel -count=1 -v -timeout 40m
func TestAndroidHerModel(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	if os.Getenv("HERMESH_ANDROID_E2E") == "" {
		t.Skip("set HERMESH_ANDROID_E2E=1 to run the Android app's end-to-end tests")
	}
	d, apk := androidBuild(t, "debug")
	w := newHerEnvironment(t).w
	// The emulator reaches this computer's loopback as 10.0.2.2: the invite names the relay there.
	relay, _, err := connaddr.Parse(w.addr)
	if err != nil {
		t.Fatal(err)
	}
	w.inviteRelay = strings.Replace(relay, "127.0.0.1", "10.0.2.2", 1)
	w.relayArgs = append(w.relayArgs, "--mcp")
	w.restartRelay()
	eventually(t, 30*time.Second, "the machine is back on the relay", func() bool {
		r := w.cli(30*time.Second, "project", "list")
		return r.code == 0 && strings.Contains(r.stdout, "owner-mac")
	})
	control := newIPhoneControl(t, w, map[string]string{})
	d.start(t, apk)
	d.joined(t, control)
	long := 30 * time.Second
	row := func(id, value string) func(uiNode) bool {
		return func(n uiNode) bool { return n.ID == id && (strings.Contains(n.Text, value) || d.holds(n, value)) }
	}

	d.tap(t, byID("her-avatar"))
	d.tap(t, byID("her-tab-settings"))
	d.tap(t, byID("her-model-page"))
	d.wait(t, long, "the sub-agents following", row("her-sub-agent-model", "Same as Main Conversation"))
	d.wait(t, long, "her own model", row("her-model", "Mock"))
	if _, ok := d.find(byID("her-sub-agent-thinking")); ok {
		t.Error("a thinking level of their own while they follow")
	}
	d.shot(t, "model-follow")

	// A model of their own, with the level it starts with; then another level, with no question asked.
	d.tap(t, byID("her-sub-agent-model"))
	d.wait(t, long, "whose model it is", byExactText("Sub-agent Model"))
	d.shot(t, "sub-agent-models")
	d.tap(t, byID("her-model-mock/mock-2"))
	d.wait(t, long, "the model chosen", row("her-sub-agent-model", "Mock Pro"))
	d.wait(t, long, "the level it starts with", row("her-sub-agent-thinking", "Medium"))
	d.tap(t, byID("her-sub-agent-thinking"))
	d.tap(t, byExactText("High"))
	d.wait(t, long, "the level chosen", row("her-sub-agent-thinking", "High"))
	if n, ok := d.find(byID("her-model")); !ok || d.holds(n, "Mock Pro") {
		t.Error("her own model changed with theirs")
	}
	d.shot(t, "model-chosen")

	// And back.
	d.tap(t, byID("her-sub-agent-model"))
	d.tap(t, byID("her-sub-agent-follow"))
	d.wait(t, long, "the sub-agents following again", row("her-sub-agent-model", "Same as Main Conversation"))
	d.gone(t, long, "their thinking level", byID("her-sub-agent-thinking"))
}

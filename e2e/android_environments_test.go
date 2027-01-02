package e2e

import (
	"os"
	"testing"
	"time"
)

// TestAndroidEnvironments: the menu's reminders and the environments page (docs/environments.md) in the Android app's
// sample workspace, as DemoUITests does on iOS. Nothing leaves the phone.
func TestAndroidEnvironments(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	if os.Getenv("HERMESH_ANDROID_E2E") == "" {
		t.Skip("set HERMESH_ANDROID_E2E=1 to run the Android app's end-to-end tests")
	}
	d, apk := androidBuild(t, "debug")
	d.start(t, apk)
	missing := func(t *testing.T, ids ...string) {
		t.Helper()
		for _, id := range ids {
			if _, ok := d.find(byID(id)); ok {
				t.Fatalf("%s on the screen", id)
			}
		}
	}

	t.Run("one reminder is in front of the others, and each is met once", func(t *testing.T) {
		d.demo(t, "-DemoDiskNearlyFull")
		d.tap(t, byID("menu"))
		d.wait(t, 15*time.Second, "the sample task in front", byID("run-demo-task"))
		d.wait(t, 5*time.Second, "how many there are", byExactText("3"))
		missing(t, "verify-pairing", "reminder-problem")
		d.tap(t, byID("reminders-all"))
		d.wait(t, 5*time.Second, "the request to connect", byID("verify-pairing"))
		d.wait(t, 5*time.Second, "its code", byExactText("Verification code DEMO"))
		d.wait(t, 5*time.Second, "the Mac mini's disk", byExactText("Mac mini’s disk is nearly full"))
		d.wait(t, 5*time.Second, "what is left on it", byExactText("Only 1.6 GB left"))

		// Closed, one is put off, and says so.
		d.tap(t, byID("verify-pairing-close"))
		d.wait(t, 5*time.Second, "that it is put off", byID("toast"))
		d.gone(t, 5*time.Second, "the request", byID("verify-pairing"))
		// The disk's: the environments page, at that machine's card; told once, it is gone from the menu.
		d.tap(t, byID("reminder-problem"))
		d.wait(t, 10*time.Second, "the machine's card", byID("machine-Mac mini"))
		d.wait(t, 5*time.Second, "what is wrong there", byText("Disk nearly full"))
		d.wait(t, 5*time.Second, "what is left there", byExactText("1.6 GB free"))
		d.gone(t, 10*time.Second, "the menu", byID("drawer"))
		d.tap(t, byID("machine-Mac mini"))
		d.wait(t, 10*time.Second, "what that breaks, on its page", byID("env-problem"))
		d.tap(t, byID("back"))
		d.tap(t, byID("menu"))
		d.wait(t, 10*time.Second, "the sample task", byID("run-demo-task"))
		missing(t, "reminders-all", "reminder-problem")
		// The account menu goes on saying it.
		d.tap(t, byID("account"))
		d.wait(t, 5*time.Second, "the machine and its problem", byExactText("Mac mini Disk nearly full"))
	})

	t.Run("a card for every environment, or the sessions through one", func(t *testing.T) {
		d.demo(t, "-DemoOfflineMachine")
		d.openEnvironments(t)
		mini := d.wait(t, 10*time.Second, "the Mac mini", byID("machine-Mac mini"))
		linux := d.wait(t, 5*time.Second, "Linux Studio", byID("machine-Linux Studio"))
		if mini.Y > linux.Y {
			t.Error("those online are not first")
		}
		d.wait(t, 5*time.Second, "what runs there", byExactText("1 running"))
		d.wait(t, 5*time.Second, "since when the other is gone", byText("Last online "))
		d.wait(t, 5*time.Second, "that it catches up by itself", byExactText("They’ll appear once it reconnects"))
		missing(t, "environments-add", "remote-desktop-Linux Studio")

		d.tap(t, byID("map-Mac mini"))
		d.wait(t, 10*time.Second, "the sessions through it", byID("through"))
		d.wait(t, 5*time.Second, "its session", byID("session-Choose a greeting"))
		missing(t, "machine-Mac mini")
		d.tap(t, byID("show-all"))
		d.gone(t, 5*time.Second, "the sessions through it", byID("through"))
		d.tap(t, byID("machine-Mac mini"))
		d.wait(t, 10*time.Second, "the environment's page", byID("env-providers"))
	})
}

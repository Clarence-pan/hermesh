package e2e

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestAndroidSharing: sharing a session with another person in the Android app's demo scenarios (DemoService.kt,
// -DemoSharing and -DemoCollab), as SharingUITests does on iOS: the owner's share panel, an invite opened here, a
// session someone shares with this owner, collaborators' messages, and Settings › Sharing. Nothing leaves the phone.
func TestAndroidSharing(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	if os.Getenv("HERMESH_ANDROID_E2E") == "" {
		t.Skip("set HERMESH_ANDROID_E2E=1 to run the Android app's end-to-end tests")
	}
	d, apk := androidBuild(t, "debug")
	d.start(t, apk)

	count := func(id string) int {
		n := 0
		for _, x := range d.screen() {
			if x.ID == id {
				n++
			}
		}
		return n
	}
	counted := func(t *testing.T, id string, want int) {
		t.Helper()
		eventually(t, 15*time.Second, id, func() bool { return count(id) == want })
	}
	menu := func(t *testing.T) {
		t.Helper()
		d.tap(t, byID("menu"))
		d.wait(t, 10*time.Second, "the menu", byID("drawer"))
	}
	// remind lists the menu's reminders and taps the one named.
	remind := func(t *testing.T, id string) {
		t.Helper()
		menu(t)
		d.tap(t, byID("reminders-all"))
		time.Sleep(500 * time.Millisecond) // it has opened
		for range 4 {
			if _, ok := d.find(byID(id)); ok {
				d.tap(t, byID(id))
				return
			}
			n := d.wait(t, 5*time.Second, "the reminders", byID("reminders"))
			x, y := strconv.Itoa(n.X), n.Y
			d.adb("shell", "input", "swipe", x, strconv.Itoa(y+100), x, strconv.Itoa(y-200), "300")
			time.Sleep(500 * time.Millisecond)
		}
		d.fail(t, id)
	}

	t.Run("the owner shares a session", func(t *testing.T) {
		d.demo(t, "-DemoSharing")
		remind(t, "reminder-share")
		d.wait(t, 15*time.Second, "the share panel", byID("share-panel"))
		if n := count("share-person"); n != 1 {
			t.Fatalf("shared with %d people, not 1", n)
		}
		d.wait(t, 5*time.Second, "an invite by email waiting", byID("share-emailed"))

		d.tap(t, byID("share-approve"))
		d.gone(t, 15*time.Second, "the request", byID("share-request"))
		counted(t, "share-person", 2)

		d.tap(t, byID("share-invite"))
		d.wait(t, 10*time.Second, "the nickname, said once", byID("share-nick"))
		d.tap(t, byID("share-nick-go"))
		d.wait(t, 15*time.Second, "the invite link", func(n uiNode) bool { return strings.HasPrefix(n.Text, "https://hermesh.io/s#") })

		d.tap(t, byID("share-withdraw"))
		d.gone(t, 15*time.Second, "the invite by email", byID("share-emailed"))
		d.tap(t, byID("share-role-menu"))
		d.tap(t, byExactText("Remove"))
		d.tap(t, byExactText("Stop Sharing"))
		counted(t, "share-person", 1)
		d.tap(t, byID("share-done"))
		d.gone(t, 10*time.Second, "the share panel", byID("share-panel"))
		d.wait(t, 10*time.Second, "the other reminders", byID("reminder-invite"))
		if _, ok := d.find(byID("reminder-share")); ok {
			t.Fatal("the request still needs an answer")
		}
	})

	t.Run("an observer watches a session", func(t *testing.T) {
		d.demo(t, "-DemoSharing")
		remind(t, "reminder-invite")
		d.tap(t, byID("share-accept-go"))
		d.wait(t, 15*time.Second, "the invite accepted", byID("share-accepted"))
		d.tap(t, byID("share-accepted-ok"))
		// Back in the menu, which it was opened from: its reminders are still listed, over the sessions.
		d.tap(t, byID("reminders-all"))
		counted(t, "shared-pending", 2)
		d.tap(t, byID("shared-demo-shared-session"))
		d.wait(t, 15*time.Second, "that it can only be watched", byID("observer-bar"))
		d.wait(t, 10*time.Second, "its question, for its owner", byID("observer-request"))
		if _, ok := d.find(byID("thread-composer")); ok {
			t.Fatal("an observer has a composer")
		}
		// Shown, not answered: a tap on an option picks nothing, so it can't be answered.
		d.tap(t, byExactText("Hello, world!"))
		time.Sleep(time.Second)
		if n, ok := d.find(byID("answer")); !ok || !n.Off {
			t.Fatalf("an observer can answer the question: %v %+v", ok, n)
		}

		d.tap(t, byID("share-faces"))
		d.wait(t, 10*time.Second, "who is here", byID("share-who"))
		d.tap(t, byExactText("Done"))
		d.gone(t, 10*time.Second, "who is here", byID("share-who"))

		d.tap(t, byID("session-more"))
		d.wait(t, 10*time.Second, "the observer's menu", byExactText("Remove This Share…"))
		if _, ok := d.find(byExactText("Invite to Collaborate…")); ok {
			t.Fatal("an observer can invite")
		}
		d.tap(t, byExactText("Remove This Share…"))
		d.tap(t, byExactText("Remove"))
		d.gone(t, 15*time.Second, "the session", byID("observer-bar"))
		if _, ok := d.find(byID("share-gone")); ok {
			t.Fatal("leaving it says its owner stopped sharing")
		}
	})

	t.Run("its owner stops sharing it while it is open", func(t *testing.T) {
		d.demo(t, "-DemoSharing -DemoSharingRevoke")
		menu(t)
		d.tap(t, byID("shared-demo-shared-session"))
		d.wait(t, 20*time.Second, "that it is no longer shared", byID("share-gone"))
	})

	t.Run("a session on an outdated machine offers no invite", func(t *testing.T) {
		d.demo(t, "-DemoSharing -DemoSharingOutdated")
		remind(t, "reminder-share")
		d.wait(t, 15*time.Second, "to update the machine", byID("share-outdated"))
		d.wait(t, 5*time.Second, "who it is shared with", byID("share-person"))
		for _, id := range []string{"share-invite", "share-email"} {
			if _, ok := d.find(byID(id)); ok {
				t.Fatalf("%s offered", id)
			}
		}
	})

	t.Run("a share notice opens its page", func(t *testing.T) {
		d.demo(t, "-DemoSharing -DemoShareNotice offer-sam")
		d.wait(t, 20*time.Second, "the share panel with the invite to confirm", byID("share-approve"))
		d.demo(t, "-DemoSharing -DemoShareNotice offer-mo")
		d.wait(t, 20*time.Second, "the invite to accept", byID("share-accept"))
	})

	t.Run("Settings lists what is shared", func(t *testing.T) {
		d.demo(t, "-DemoSharing")
		menu(t)
		d.tap(t, byID("account"))
		d.tap(t, byExactText("Settings"))
		d.tap(t, byID("account-sharing"))
		for _, id := range []string{"nickname-row", "sharing-share", "sharing-with-me"} {
			d.wait(t, 10*time.Second, id, byID(id))
		}
	})

	t.Run("collaborators", func(t *testing.T) {
		d.demo(t, "-DemoCollab")
		menu(t)
		// The owner's side: the session counts the message that waits.
		d.tap(t, byID("row-proposals"))
		d.wait(t, 15*time.Second, "the message that waits", byID("proposals"))
		d.wait(t, 5*time.Second, "who wrote the last one, and who confirmed it", byText("Lin Chen · Confirmed by you"))
		d.tap(t, byID("proposal"))
		d.tap(t, byID("proposal-send"))
		d.gone(t, 15*time.Second, "the message that waited", byID("proposals"))
		counted(t, "message-byline", 2)

		d.tap(t, byID("session-more"))
		d.tap(t, byExactText("Invite to Collaborate…"))
		d.wait(t, 15*time.Second, "Lin's role", byText("Collaborator · I Confirm"))
		d.tap(t, byID("share-role-menu"))
		d.tap(t, byExactText("Can only view")) // the Observer choice, by its note
		d.wait(t, 10*time.Second, "Lin as an observer", func(n uiNode) bool { return n.ID == "share-role-menu" })
		d.gone(t, 10*time.Second, "Lin as a collaborator", byText("Collaborator · I Confirm"))
		d.tap(t, byExactText("Collaborator"))
		d.wait(t, 10*time.Second, "how their messages are sent", byID("share-invite-send"))
		d.wait(t, 5*time.Second, "whose account their messages use", byID("share-collab-note"))
		d.tap(t, byID("share-done"))

		// The collaborator's side.
		menu(t)
		d.tap(t, byID("shared-demo-shared-session"))
		d.wait(t, 15*time.Second, "that its owner confirms each message", byID("collab-note"))
		if _, ok := d.find(byID("observer-bar")); ok {
			t.Fatal("a collaborator can only watch")
		}
		d.wait(t, 5*time.Second, "my earlier message, confirmed", byText("Confirmed by Alex Kim"))
		d.typeInto(t, byID("thread-composer"), "Check the sign-out page too.")
		d.tap(t, byID("thread-send"))
		d.wait(t, 15*time.Second, "my message, waiting", byID("proposals"))
		d.hideKeyboard()
		d.tap(t, byID("proposal"))
		d.tap(t, byID("proposal-edit"))
		d.wait(t, 10*time.Second, "its text to change", func(n uiNode) bool {
			return n.ID == "thread-composer" && n.Text == "Check the sign-out page too."
		})
		d.adb("shell", "input", "text", "%sThanks.")
		d.wait(t, 10*time.Second, "what was added, at its end", func(n uiNode) bool {
			return n.ID == "thread-composer" && n.Text == "Check the sign-out page too. Thanks."
		})
		d.tap(t, byID("thread-send"))
		d.wait(t, 15*time.Second, "its next version", func(n uiNode) bool {
			return n.ID == "proposal-text" && n.Text == "Check the sign-out page too. Thanks."
		})
		d.tap(t, byID("proposal-withdraw"))
		d.gone(t, 15*time.Second, "the message withdrawn", byID("proposals"))
	})
}

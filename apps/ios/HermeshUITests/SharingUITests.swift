import XCTest

/// Sharing a session with another person to observe (docs/collaboration.md §3), in the demo's sharing scenario
/// (-DemoSharing, DemoSharing.swift): the owner's share panel, an invite opened here, a session someone shares with
/// this owner, and Settings › Sharing.
final class SharingUITests: XCTestCase {
    let app = XCUIApplication()

    override func setUp() {
        continueAfterFailure = false
        // Each test sees the nickname said once, whatever an earlier one accepted.
        app.launchArguments = ["-DemoSharing", "-share.nickShown", "NO", "-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
    }

    /// The owner's side: someone asking to observe, approved from Needs You; an invite link made after the
    /// nickname is said once; someone removed.
    func testOwnerSharesASession() {
        app.launch()
        enter()
        XCTAssertTrue(app.descendants(matching: .any)["need-share-request"].waitForExistence(timeout: 15), "someone asking to observe, on Work")
        shot("owner-needs")
        tap("share-request-review")
        XCTAssertTrue(element("share-panel").waitForExistence(timeout: 10))
        XCTAssertEqual(all("share-person").count, 1, "shared with one person")
        XCTAssertTrue(element("share-request").exists && element("share-emailed").exists)
        XCTAssertTrue(element("share-email").exists, "invites by email")
        shot("owner-panel")

        tap("share-approve")
        XCTAssertTrue(element("share-request").waitForNonExistence(timeout: 10))
        XCTAssertEqual(all("share-person").count, 2, "the one asking is now shared with")

        // Under the role to invite as: scrolled clear of the demo's bar at the bottom.
        app.swipeUp()
        tap("share-invite")
        XCTAssertTrue(element("share-nick").waitForExistence(timeout: 10), "the first invite says the nickname they see")
        shot("owner-nickname")
        tap("share-nick-go")
        XCTAssertTrue(element("share-link").waitForExistence(timeout: 10))
        XCTAssertTrue((element("share-link").label).hasPrefix("https://hermesh.io/s#"), element("share-link").label)
        shot("owner-link")

        tap("share-withdraw")
        XCTAssertTrue(element("share-emailed").waitForNonExistence(timeout: 10), "the invite by email withdrawn")
        all("share-role-menu").firstMatch.tap()
        tap("share-revoke")
        tapAlert("停止共享")
        XCTAssertTrue(waitCount("share-person", 1), "one stopped")
        tap("share-done")
        XCTAssertTrue(element("share-panel").waitForNonExistence(timeout: 10))
        XCTAssertFalse(element("need-share-request").exists, "nothing left to answer")
    }

    /// The observer's side: an invite by email accepted, the shared session in the menu, watched only, who is here,
    /// and leaving it.
    func testObserverWatchesASession() {
        app.launch()
        enter()
        XCTAssertTrue(element("need-share-invite").waitForExistence(timeout: 15), "an invite to observe, on Work")
        tap("share-invite-review")
        XCTAssertTrue(element("share-accept").waitForExistence(timeout: 10))
        shot("observer-accept")
        tap("share-accept-go")
        XCTAssertTrue(element("share-accepted").waitForExistence(timeout: 10))
        shot("observer-waiting")
        tap("share-accepted-ok")

        openMenu()
        XCTAssertTrue(element("shared-demo-shared-session").waitForExistence(timeout: 10), "Shared with Me, in the menu")
        XCTAssertEqual(all("shared-pending").count, 2, "the invite accepted waits for its owner, with the one before it")
        shot("observer-menu")
        tap("shared-demo-shared-session")

        XCTAssertTrue(element("observer-bar").waitForExistence(timeout: 15), "the composer's place says it can only be watched")
        XCTAssertTrue(element("observer-request").waitForExistence(timeout: 10), "its question, waiting for its owner")
        XCTAssertFalse(element("prompt-sender").exists, "no composer")
        XCTAssertFalse(app.buttons["answer"].isEnabled, "the question can't be answered here")
        shot("observer-session")

        tap("share-faces")
        XCTAssertTrue(element("share-who").waitForExistence(timeout: 10))
        shot("observer-who")
        app.buttons["完成"].firstMatch.tap()
        XCTAssertTrue(element("share-who").waitForNonExistence(timeout: 10))

        tap("session-more")
        XCTAssertTrue(element("share-remove").waitForExistence(timeout: 10))
        XCTAssertFalse(element("session-share").exists, "nothing of the owner's menu")
        shot("observer-more")
        tap("share-remove")
        tapAlert("移除")
        XCTAssertTrue(element("observer-bar").waitForNonExistence(timeout: 10), "left the session")
        XCTAssertFalse(element("share-gone").exists, "leaving it is no news")
    }

    /// Its owner stops sharing the session while it is open (-DemoSharingRevoke: three seconds after it opens).
    func testOwnerStopsSharing() {
        app.launchArguments.append("-DemoSharingRevoke")
        app.launch()
        tap("try-demo")
        openMenu()
        tap("shared-demo-shared-session")
        XCTAssertTrue(element("observer-bar").waitForExistence(timeout: 15))
        XCTAssertTrue(element("share-gone").waitForExistence(timeout: 20), "the page says so")
        shot("observer-gone")
    }

    /// A session on a machine too old to be observed (-DemoSharingOutdated): the panel says to update it, and
    /// offers no invite.
    func testOutdatedMachineOffersNoInvite() {
        app.launchArguments.append("-DemoSharingOutdated")
        app.launch()
        enter()
        tap("share-request-review")
        XCTAssertTrue(element("share-outdated").waitForExistence(timeout: 10), "the panel says to update the machine")
        shot("owner-outdated")
        XCTAssertFalse(element("share-invite").exists, "no invite link")
        XCTAssertFalse(element("share-email").exists, "no invite by email")
        XCTAssertTrue(element("share-person").exists, "who it is shared with, as before")
    }

    /// A share notice tapped: an accepted invite opens its share panel, an email invite the accept sheet.
    func testShareNoticeOpensItsPage() {
        app.launchArguments += ["-DemoShareNotice", "offer-sam"]
        app.launch()
        tap("try-demo")
        XCTAssertTrue(element("share-approve").waitForExistence(timeout: 15), "the share panel with Sam's invite to confirm")
        app.terminate()
        app.launchArguments = app.launchArguments.dropLast(2) + ["-DemoShareNotice", "offer-mo"]
        app.launch()
        tap("try-demo")
        XCTAssertTrue(element("share-accept").waitForExistence(timeout: 15), "the accept sheet for Mo's invite")
    }

    /// Settings › Sharing: the nickname, what this owner shares by person, and what is shared with it.
    func testSharingSettings() {
        app.launch()
        tap("try-demo")
        openMenu()
        tap("account")
        app.openAccountSettings()
        tap("account-sharing")
        XCTAssertTrue(element("nickname-row").waitForExistence(timeout: 10))
        shot("settings-sharing")
        XCTAssertTrue(element("sharing-share").exists, "what this owner shares")
        XCTAssertTrue(element("sharing-with-me").exists, "what is shared with it")
    }

    /// Collaborators (-DemoCollab, docs/collaboration-collaborator.md §3): the owner finds a waiting message by its
    /// count, sends it and changes the person's role; a collaborator submits a message, which waits, then edits and
    /// withdraws it.
    func testCollaborators() {
        app.launchArguments.append("-DemoCollab")
        app.launch()
        tap("try-demo")
        openMenu()
        XCTAssertTrue(element("row-proposals").waitForExistence(timeout: 15), "the session counts its waiting message")
        shot("collab-menu")
        labelled("添加欢迎页面").tap()
        XCTAssertTrue(element("proposals").waitForExistence(timeout: 15), "Lin's message waits for the owner")
        XCTAssertTrue(all("message-byline").allElementsBoundByIndex.contains { $0.label.contains("Lin Chen · 由你确认") }, "who wrote it, and who confirmed it")
        tap("proposal")
        XCTAssertTrue(element("proposal-send").waitForExistence(timeout: 10))
        shot("collab-owner-waiting")
        tap("proposal-send")
        XCTAssertTrue(element("proposals").waitForNonExistence(timeout: 10), "sent")
        XCTAssertTrue(waitCount("message-byline", 2), "the sent message says who wrote it")

        tap("session-more")
        tap("session-share")
        XCTAssertTrue(element("share-role-menu").waitForExistence(timeout: 10))
        XCTAssertTrue(element("share-role-menu").label.contains("需要我确认"), element("share-role-menu").label)
        tap("share-role-menu")
        labelled("观察者").tap()
        XCTAssertTrue(waitLabel("share-role-menu", "观察者"), "Lin is now an observer")
        app.segmentedControls["share-invite-role"].buttons["协作者"].tap()
        XCTAssertTrue(element("share-invite-send").waitForExistence(timeout: 5), "how their messages are sent")
        XCTAssertTrue(element("share-collab-note").exists, "whose account their messages use, said once")
        shot("collab-owner-panel")
        tap("share-done")

        openMenu()
        tap("shared-demo-shared-session")
        XCTAssertTrue(element("collab-note").waitForExistence(timeout: 15), "a collaborator's messages wait for Alex")
        XCTAssertFalse(element("observer-bar").exists, "not only watching")
        XCTAssertTrue(all("message-byline").allElementsBoundByIndex.contains { $0.label.contains("由 Alex Kim 确认") }, "my earlier message, confirmed by Alex")
        tap("thread-composer")
        app.typeText("Check the sign-out page too.")
        tap("thread-send")
        XCTAssertTrue(element("proposals").waitForExistence(timeout: 10), "the message waits")
        shot("collab-waiting")
        tap("proposal")
        tap("proposal-edit")
        app.typeText(" Thanks.")
        tap("thread-send")
        XCTAssertTrue(element("proposal-text").waitForExistence(timeout: 10))
        XCTAssertTrue(waitLabel("proposal-text", "Thanks."), "saved as its next version")
        tap("proposal-withdraw")
        XCTAssertTrue(element("proposals").waitForNonExistence(timeout: 10), "withdrawn")
    }

    // MARK: Helpers

    private func labelled(_ prefix: String) -> XCUIElement {
        let e = app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", prefix)).firstMatch
        XCTAssertTrue(e.waitForExistence(timeout: 10), prefix)
        return e
    }

    private func waitLabel(_ id: String, _ text: String) -> Bool {
        let deadline = Date().addingTimeInterval(10)
        while Date() < deadline {
            if element(id).label.contains(text) { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.25))
        }
        return false
    }

    private func enter() {
        tap("try-demo")
        openMenu()
        tap("overview-place")
    }

    /// The menu: beside the page on a wide iPad, behind its button elsewhere.
    private func openMenu() {
        if app.buttons["menu"].waitForExistence(timeout: 5), app.buttons["menu"].isHittable { app.buttons["menu"].tap() }
    }

    private func element(_ id: String) -> XCUIElement { app.descendants(matching: .any)[id].firstMatch }

    private func all(_ id: String) -> XCUIElementQuery { app.descendants(matching: .any).matching(identifier: id) }

    private func waitCount(_ id: String, _ n: Int) -> Bool {
        let deadline = Date().addingTimeInterval(10)
        while Date() < deadline {
            if all(id).count == n { return true }
            RunLoop.current.run(until: Date().addingTimeInterval(0.25))
        }
        return false
    }

    private func tapAlert(_ title: String) {
        let button = app.alerts.buttons[title].firstMatch
        XCTAssertTrue(button.waitForExistence(timeout: 10), title)
        button.tap()
    }

    private func shot(_ name: String) {
        let s = XCTAttachment(screenshot: app.screenshot())
        s.name = name
        s.lifetime = .keepAlways
        add(s)
    }

    private func tap(_ identifier: String) {
        let all = all(identifier)
        XCTAssertTrue(all.firstMatch.waitForExistence(timeout: 20), identifier)
        let deadline = Date().addingTimeInterval(5)
        var front = all.allElementsBoundByIndex.first { $0.isHittable }
        while front == nil && Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.25))
            front = all.allElementsBoundByIndex.first { $0.isHittable }
        }
        (front ?? all.firstMatch).tap()
    }
}

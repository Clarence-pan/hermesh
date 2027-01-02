import XCTest

extension XCUIApplication {
    /// The account menu's Settings (DrawerView's `account-settings-open`). Its label is two lines, Settings over who
    /// and whether connected, and a menu item with a second line keeps no accessibility identifier; so it is also
    /// found among the open menu's items by its first line.
    var accountSettingsItem: XCUIElement { accountItem("account-settings-open", titles: ["Settings", "设置"]) }

    /// The account menu's Usage and Limits (`account-usage-open`): two lines too while a limit runs low.
    var accountUsageItem: XCUIElement { accountItem("account-usage-open", titles: ["Usage and Limits", "用量与额度"]) }

    /// The account menu's Environments (`account-environments-open`): two lines too while something keeps one from working.
    var accountEnvironmentsItem: XCUIElement { accountItem("account-environments-open", titles: ["Environments", "环境"]) }

    private func accountItem(_ id: String, titles: [String]) -> XCUIElement {
        let byID = descendants(matching: .any).matching(identifier: id).firstMatch
        if byID.exists { return byID }
        let first = NSPredicate(format: "label BEGINSWITH %@ OR label BEGINSWITH %@", titles[0], titles[1])
        return collectionViews.buttons.matching(first).firstMatch
    }

    /// Waits for the account menu's Settings, then taps it.
    func openAccountSettings(file: StaticString = #filePath, line: UInt = #line) {
        waitAndTap("the account menu's Settings", file: file, line: line) { accountSettingsItem }
    }

    /// Waits for the account menu's Usage and Limits, then taps it: the sheet's views.
    @discardableResult
    func openUsageLimits(file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        waitAndTap("the account menu's Usage and Limits", file: file, line: line) { accountUsageItem }
        let views = segmentedControls["usage-limits-views"]
        XCTAssertTrue(views.waitForExistence(timeout: 10), "Usage and Limits", file: file, line: line)
        return views
    }

    /// Waits for the account menu's Environments, then taps it: the page with the link map and a card for each.
    func openEnvironments(file: StaticString = #filePath, line: UInt = #line) {
        waitAndTap("the account menu's Environments", file: file, line: line) { accountEnvironmentsItem }
        XCTAssertTrue(navigationBars.matching(NSPredicate(format: "identifier IN %@", ["Environments", "环境"])).firstMatch.waitForExistence(timeout: 15),
                      "Environments", file: file, line: line)
    }

    /// A reminder in the open menu; behind others, once they are all listed.
    func reminder(_ id: String, timeout: TimeInterval = 20, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let card = buttons[id].firstMatch, all = buttons["reminders-all"].firstMatch
        var listed = false
        let deadline = Date().addingTimeInterval(timeout)
        while !(card.exists && card.isHittable) && Date() < deadline {
            if !listed, all.exists, all.isHittable {
                all.tap()
                listed = true
            }
            RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        }
        XCTAssertTrue(card.exists, "the reminder \(id)", file: file, line: line)
        return card
    }

    /// The reminders, once listed, stacked again: they stand over the end of the menu's sessions.
    func stackReminders() {
        let all = buttons["reminders-all"].firstMatch
        if all.exists, all.isHittable, ["Expanded", "已展开"].contains(all.value as? String ?? "") {
            all.tap()
            RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        }
    }

    /// On the environments' page, opens a session from the list of those through a machine, whose node on the link map
    /// is picked: it opens over the page, with a way back, as one from the menu has none.
    func openSession(_ title: String, through machine: String = "Mac mini", file: StaticString = #filePath, line: UInt = #line) {
        let node = descendants(matching: .any)["map-\(machine)"].firstMatch, list = descendants(matching: .any)["through"].firstMatch
        XCTAssertTrue(node.waitForExistence(timeout: 15), "\(machine) on the link map", file: file, line: line)
        if !list.exists { node.tap() }
        XCTAssertTrue(list.waitForExistence(timeout: 10), "the sessions through \(machine)", file: file, line: line)
        let row = list.descendants(matching: .any)["session-\(title)"].firstMatch
        for _ in 0..<6 where !row.exists || !row.isHittable { swipeUp() }
        for _ in 0..<6 where !row.exists || !row.isHittable { swipeDown() }
        XCTAssertTrue(row.waitForExistence(timeout: 10), "\(title), through \(machine)", file: file, line: line)
        row.tap()
        XCTAssertTrue(buttons["session-info"].waitForExistence(timeout: 10), "the page of \(title)", file: file, line: line)
    }

    private func waitAndTap(_ name: String, file: StaticString, line: UInt, _ find: () -> XCUIElement) {
        let deadline = Date().addingTimeInterval(20)
        while !find().exists && Date() < deadline { RunLoop.current.run(until: Date().addingTimeInterval(0.2)) }
        let item = find()
        XCTAssertTrue(item.exists, name, file: file, line: line)
        item.tap()
    }
}

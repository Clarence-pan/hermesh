import XCTest

/// What the app costs while it sits in a state (`-DemoPerfSuite -DemoPowerProbe`): each state is reached, left alone
/// for a while, and marked in the log (`POWER_MARK name begin|end <unix time>`). The cost is read from outside by
/// `apps/ios/scripts/power-probe.py` (CPU, energy, wakeups, memory; the app and the Simulator's render server), so
/// nothing in the app disturbs what is measured. `apps/ios/scripts/test-power.sh` runs both and prints the table.
final class PowerUITests: XCTestCase {
    private let app = XCUIApplication()

    override func setUpWithError() throws {
        try XCTSkipUnless(
            ProcessInfo.processInfo.environment["HERMESH_POWER_SUITE"] == "1",
            "Set TEST_RUNNER_HERMESH_POWER_SUITE=1 (apps/ios/scripts/test-power.sh) to run the steady-state power suite."
        )
        continueAfterFailure = true
        XCUIDevice.shared.orientation = .portrait
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-DemoPerfSuite", "-DemoPowerProbe"]
        app.launch()
    }

    func testSteadyStatePower() throws {
        let tryDemo = app.buttons["try-demo"]
        XCTAssertTrue(tryDemo.waitForExistence(timeout: 15), "try-demo button")
        tryDemo.tap()
        XCTAssertTrue(element("her-reply").waitForExistence(timeout: 15), "Her's conversation")
        hold("01_her_conversation_idle", seconds: 20)

        tap("menu")
        hold("02_menu_open_running_sessions", seconds: 15)
        tap("account")
        app.openEnvironments()
        hold("03_environments_8_running", seconds: 20)

        openSessionFromMenu("Live Streaming Stress")
        hold("04_session_streaming_reply", seconds: 40)

        openSessionFromMenu("Refactor WebSocket multiplex framing")
        hold("05_session_running_tool", seconds: 20)

        openSessionFromMenu("Mega 80-Turn Architecture")
        hold("06_session_idle", seconds: 15)

        // Away, with a session streaming on the page left behind.
        openSessionFromMenu("Live Streaming Stress")
        usleep(2_000_000)
        XCUIDevice.shared.press(.home)
        hold("07_background_streaming_page", seconds: 25)
        app.activate()
        XCTAssertTrue(app.buttons["session-info"].waitForExistence(timeout: 12), "back on the session")
        hold("08_foreground_again_streaming", seconds: 15)
    }

    // MARK: - Helpers

    /// Leaves the app alone for `seconds` (no accessibility query reaches it), between two marks.
    private func hold(_ name: String, seconds: Double) {
        usleep(2_500_000) // the page's entrance settles first
        mark(name, "begin")
        Thread.sleep(forTimeInterval: seconds)
        mark(name, "end")
    }

    private func mark(_ name: String, _ edge: String) {
        let line = String(format: "POWER_MARK %@ %@ %.3f", name, edge, Date().timeIntervalSince1970)
        print(line)
        XCTContext.runActivity(named: line) { _ in }
    }

    private func element(_ id: String) -> XCUIElement {
        app.descendants(matching: .any)[id].firstMatch
    }

    private func tap(_ id: String, file: StaticString = #filePath, line: UInt = #line) {
        let e = element(id)
        XCTAssertTrue(e.waitForExistence(timeout: 12), "Missing element \(id)", file: file, line: line)
        e.tap()
    }

    private func openSessionFromMenu(_ title: String) {
        tap("menu")
        let drawer = element("drawer"), row = drawer.descendants(matching: .any)["session-\(title)"].firstMatch
        // By its frame: isHittable fails the test outright on a row the list keeps but has not placed on screen.
        let inView = { row.exists && !row.frame.isEmpty && row.frame.minY > self.element("search").frame.maxY && row.frame.maxY < self.element("reminders").frame.minY }
        usleep(800_000) // the menu opens on the row of the session shown
        for _ in 0 ..< 5 where !inView() { drawer.swipeDown() }
        for _ in 0 ..< 8 where !inView() { drawer.swipeUp() }
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the menu's row \(title)")
        row.tap()
        XCTAssertTrue(app.buttons["session-info"].waitForExistence(timeout: 12), "Opened session \(title)")
    }
}

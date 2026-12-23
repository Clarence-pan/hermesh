import Foundation

/// 与 packages/core readonlyFork.ts 同一段给代理的英文指令。
enum ReadOnlyFork {
    static let prompt = "This is a read-only fork of the current conversation. Do not execute or continue the original task. Do not modify files, and do not run commands that change the workspace, git state, or any external system. You may only do read-only review, analysis, and answer questions."
    static let summary = "Please summarize the current progress of this conversation: what has been done, what is in progress, and what remains. Do not continue the original task."

    private static let key = "readonly-fork-pending"

    struct Pending: Codable {
        var plan: Bool
    }

    static func remember(_ sessionID: String, plan: Bool) {
        var all = load()
        all[sessionID] = Pending(plan: plan)
        save(all)
    }

    static func pending(_ sessionID: String) -> Pending? {
        load()[sessionID]
    }

    static func clear(_ sessionID: String) {
        var all = load()
        all.removeValue(forKey: sessionID)
        save(all)
    }

    static func firstMessage(_ userText: String) -> String {
        let text = userText.trimmingCharacters(in: .whitespacesAndNewlines)
        return text.isEmpty ? prompt : prompt + "\n\n" + text
    }

    static func summaryMessage() -> String {
        prompt + "\n\n" + summary
    }

    private static func load() -> [String: Pending] {
        guard let data = UserDefaults.standard.data(forKey: key) else { return [:] }
        return (try? JSONDecoder().decode([String: Pending].self, from: data)) ?? [:]
    }

    private static func save(_ all: [String: Pending]) {
        UserDefaults.standard.set(try? JSONEncoder().encode(all), forKey: key)
    }
}

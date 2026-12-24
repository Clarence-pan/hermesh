import Foundation
import HermeshSessions
import Security

/// 本机语音输入设置。开关和字段在 UserDefaults，API Key 在 Keychain。
enum VoiceStore {
    private static let key = "voice-input"
    private static let keychainAccount = "bailian-api-key"

    struct Settings: Codable, Equatable {
        var enabled = false
        var region = "cn-beijing"
        var workspaceId = ""
        var customEndpoint = ""
        var model = voiceDefaultModel
        var languageHints = "zh, en"
        var keepDialect = false
        var includeMeta = true
        var includeTurns = true
        var glossary = ""
    }

    static func load() -> Settings {
        guard let data = UserDefaults.standard.data(forKey: key),
              let s = try? JSONDecoder().decode(Settings.self, from: data) else { return Settings() }
        return s
    }

    static func save(_ settings: Settings) {
        if let data = try? JSONEncoder().encode(settings) {
            UserDefaults.standard.set(data, forKey: key)
        }
    }

    static var apiKey: String {
        get { readKey() }
        set { writeKey(newValue) }
    }

    static var hasApiKey: Bool { !readKey().isEmpty }

    private static func query() -> [CFString: Any] {
        [kSecClass: kSecClassGenericPassword, kSecAttrService: "com.hermesh.voice", kSecAttrAccount: keychainAccount]
    }

    private static func readKey() -> String {
        var q = query()
        q[kSecReturnData] = true
        var item: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &item) == errSecSuccess, let data = item as? Data else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    private static func writeKey(_ value: String) {
        SecItemDelete(query() as CFDictionary)
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        var add = query()
        add[kSecValueData] = Data(trimmed.utf8)
        add[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        SecItemAdd(add as CFDictionary, nil)
    }
}

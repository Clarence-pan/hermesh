import Foundation

// 常用语：slug 校验、`$` 唤起与展开。A port of packages/core/src/snippets.ts.

public struct Snippet: Equatable, Sendable, Codable, Identifiable {
    public var id: String { slug }
    public var slug: String
    public var content: String

    public init(slug: String, content: String) {
        self.slug = slug
        self.content = content
    }
}

public struct SnippetHit: Equatable, Sendable {
    public var start: Int
    public var query: String

    public init(start: Int, query: String) {
        self.start = start
        self.query = query
    }
}

private let snippetSlugChars = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "_-"))

private func isSnippetSlugChar(_ ch: Character) -> Bool {
    ch.unicodeScalars.allSatisfy { snippetSlugChars.contains($0) || CharacterSet.letters.contains($0) }
}

/// 去掉首尾空白和多余的 `$` 前缀。
public func normalizeSlug(_ raw: String) -> String {
    var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    while s.hasPrefix("$") { s.removeFirst() }
    return s.trimmingCharacters(in: .whitespacesAndNewlines)
}

public func validSlug(_ slug: String) -> Bool {
    !slug.isEmpty && slug.allSatisfy(isSnippetSlugChar)
}

public func cleanSnippet(slug: String, content: String) -> Snippet? {
    let clean = normalizeSlug(slug)
    guard validSlug(clean), !content.isEmpty else { return nil }
    return Snippet(slug: clean, content: content)
}

public func uniqueSnippets(_ list: [Snippet]) -> [Snippet] {
    var order: [String] = []
    var seen: [String: Snippet] = [:]
    for item in list {
        guard let clean = cleanSnippet(slug: item.slug, content: item.content) else { continue }
        if seen[clean.slug] == nil { order.append(clean.slug) }
        seen[clean.slug] = clean
    }
    return order.compactMap { seen[$0] }
}

public func snippetPreview(_ content: String, max: Int = 80) -> String {
    let one = content.replacingOccurrences(of: "\\s+", with: " ", options: .regularExpression)
        .trimmingCharacters(in: .whitespacesAndNewlines)
    if one.count <= max { return one }
    return String(one.prefix(max)) + "…"
}

public func filterSnippets(_ snippets: [Snippet], query: String) -> [Snippet] {
    let q = query.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
    return snippets.filter { fuzzyMatch($0.slug, query) || $0.content.lowercased().contains(q) }
}

/// 光标前若是 `$` 或 `$slug`（`$` 在开头或空白之后），取出过滤词。
public func snippetQuery(_ text: String, caret: Int? = nil) -> SnippetHit? {
    let chars = Array(text)
    let at = max(0, min(caret ?? chars.count, chars.count))
    var i = at
    while i > 0, isSnippetSlugChar(chars[i - 1]) { i -= 1 }
    guard i > 0, chars[i - 1] == "$" else { return nil }
    let start = i - 1
    if start > 0, !chars[start - 1].isWhitespace { return nil }
    return SnippetHit(start: start, query: String(chars[i ..< at]))
}

public func expandSnippet(_ text: String, start: Int, caret: Int, content: String) -> (text: String, caret: Int) {
    let chars = Array(text)
    let from = max(0, min(start, chars.count))
    let to = max(from, min(caret, chars.count))
    let next = String(chars[..<from]) + content + String(chars[to...])
    return (next, from + content.count)
}

public func insertSnippet(_ text: String, caret: Int, content: String) -> (text: String, caret: Int) {
    let at = max(0, min(caret, text.count))
    return expandSnippet(text, start: at, caret: at, content: content)
}

/// 本机保存的常用语，与 composer 选项同一层设备偏好。
public final class SnippetStore {
    public static let defaultStorageKey = "prompt-snippets"

    private let defaults: UserDefaults
    private let storageKey: String
    private let persistent: Bool
    private var memory: [Snippet] = []

    public init(persistent: Bool = true, defaults: UserDefaults = .standard, storageKey: String = SnippetStore.defaultStorageKey) {
        self.persistent = persistent
        self.defaults = defaults
        self.storageKey = storageKey
    }

    public func list() -> [Snippet] {
        if !persistent { return memory }
        guard let data = defaults.data(forKey: storageKey) else { return [] }
        return uniqueSnippets((try? JSONDecoder().decode([Snippet].self, from: data)) ?? [])
    }

    @discardableResult
    public func save(_ list: [Snippet]) -> [Snippet] {
        let clean = uniqueSnippets(list)
        if persistent {
            defaults.set(try? JSONEncoder().encode(clean), forKey: storageKey)
        } else {
            memory = clean
        }
        return clean
    }
}

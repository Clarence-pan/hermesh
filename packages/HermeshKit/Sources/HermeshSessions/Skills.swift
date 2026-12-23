import Foundation
import HermeshProto

// 输入框引用 skill：按 agent 选用各自的写法，并做名称/描述过滤。

public struct SkillHint: Equatable, Sendable, Identifiable {
    public var id: String { "\(name)\0\(path)" }
    public var name: String
    public var description: String
    public var path: String
    public var source: String

    public init(name: String, description: String, path: String = "", source: String = "") {
        self.name = name
        self.description = description
        self.path = path
        self.source = source
    }
}

public struct SlashHint: Equatable, Sendable, Identifiable {
    public var id: String { "\(kind)\0\(mention)\0\(label)" }
    public var label: String
    public var desc: String
    public var kind: String
    public var mention: String
    public var source: String

    public init(label: String, desc: String, kind: String, mention: String, source: String = "") {
        self.label = label
        self.desc = desc
        self.kind = kind
        self.mention = mention
        self.source = source
    }
}

/// Her、Pi 与 OMP 用 `/skill:name`，Codex 用 `$name`，其余 coding agent 用 `/name`。
public func skillMention(agent: String, name: String) -> String {
    if agent == "her" || agent == "pi" || agent == "omp" { return "/skill:\(name)" }
    if agent == "codex" { return "$\(name)" }
    return "/\(name)"
}

public func skillAgentKey(_ inst: Hermesh_Session_V1_ProviderInstance?) -> String {
    guard let inst else { return "" }
    if inst.driver == "her" || inst.instanceID == "her" { return "her" }
    if inst.driver == "acp", !inst.acpFlavor.isEmpty { return inst.acpFlavor }
    return inst.driver.isEmpty ? inst.instanceID : inst.driver
}

public func skillHints(from inst: Hermesh_Session_V1_ProviderInstance?) -> [SkillHint] {
    (inst?.skills ?? []).filter { !$0.name.isEmpty }.map {
        SkillHint(name: $0.name, description: $0.description_p.isEmpty ? $0.path : $0.description_p, path: $0.path, source: $0.source)
    }
}

public func fuzzyMatch(_ text: String, _ query: String) -> Bool {
    let t = text.lowercased()
    let q = query.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
    if q.isEmpty { return true }
    if t.contains(q) { return true }
    var i = q.startIndex
    for ch in t {
        if ch == q[i] {
            i = q.index(after: i)
            if i == q.endIndex { return true }
        }
    }
    return false
}

public func filterSkills(_ skills: [SkillHint], query: String) -> [SkillHint] {
    let q = query.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
    return skills.filter { fuzzyMatch($0.name, query) || $0.description.lowercased().contains(q) }
}

/// 输入以 `/` 开头且尚未出现空格时，取出过滤词。
public func slashQuery(_ text: String) -> String? {
    guard text.hasPrefix("/"), !text.contains(where: \.isWhitespace) else { return nil }
    return String(text.dropFirst())
}

public func filterSlashHints(_ hints: [SlashHint], query: String) -> [SlashHint] {
    let q = query.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
    return hints.filter { fuzzyMatch($0.label, query) || fuzzyMatch($0.mention, query) || $0.desc.lowercased().contains(q) }
}

public func insertMention(_ text: String, _ mention: String) -> String {
    let token = mention.hasSuffix(" ") ? mention : mention + " "
    if slashQuery(text) != nil { return token }
    let trimmed = text.replacingOccurrences(of: "\\s+$", with: "", options: .regularExpression)
    return trimmed.isEmpty ? token : trimmed + " " + token
}

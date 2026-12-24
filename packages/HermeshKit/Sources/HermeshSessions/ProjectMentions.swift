import Foundation

// `@` 引用项目：按 machineId + projectId 定位。A port of packages/core/src/projectMentions.ts.

public struct ProjectRef: Equatable, Sendable, Identifiable {
    public var id: String { "\(machineId)\0\(projectId)" }
    public var machineId: String
    public var machineName: String
    public var projectId: String
    public var description: String

    public init(machineId: String, machineName: String, projectId: String, description: String = "") {
        self.machineId = machineId
        self.machineName = machineName
        self.projectId = projectId
        self.description = description
    }
}

public struct ProjectMentionHit: Equatable, Sendable {
    public var start: Int
    public var query: String

    public init(start: Int, query: String) {
        self.start = start
        self.query = query
    }
}

private func machineToken(_ p: ProjectRef, _ projects: [ProjectRef]) -> String {
    let name = p.machineName.trimmingCharacters(in: .whitespacesAndNewlines)
    let taken = projects.contains { $0.machineId != p.machineId && $0.machineName.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == name.lowercased() }
    if !name.isEmpty, !name.contains(where: \.isWhitespace), !name.contains("/"), !taken { return name }
    return p.machineId
}

public func projectNameShared(_ projects: [ProjectRef], projectId: String) -> Bool {
    Set(projects.filter { $0.projectId == projectId }.map(\.machineId)).count > 1
}

/// 名字唯一用 `@foo`，重名用 `@机器/foo`。
public func projectMention(_ p: ProjectRef, projects: [ProjectRef]) -> String {
    if !projectNameShared(projects, projectId: p.projectId) { return "@\(p.projectId)" }
    return "@\(machineToken(p, projects))/\(p.projectId)"
}

public func projectMentionLabel(_ p: ProjectRef, projects: [ProjectRef]) -> String {
    if !projectNameShared(projects, projectId: p.projectId) { return p.projectId }
    let env = p.machineName.trimmingCharacters(in: .whitespacesAndNewlines)
    return "\(p.projectId) · \(env.isEmpty ? p.machineId : env)"
}

public func projectRefsOf(projects: [(machineId: String, projectId: String, description: String)], machines: [(machineId: String, machineName: String)]) -> [ProjectRef] {
    let names = Dictionary(uniqueKeysWithValues: machines.map { ($0.machineId, $0.machineName.isEmpty ? $0.machineId : $0.machineName) })
    return projects.compactMap { p in
        guard !p.machineId.isEmpty, !p.projectId.isEmpty else { return nil }
        return ProjectRef(machineId: p.machineId, machineName: names[p.machineId] ?? p.machineId, projectId: p.projectId, description: p.description)
    }
}

/// 光标前若是 `@` 或 `@query`（`@` 在开头或空白之后），取出过滤词。
public func projectQuery(_ text: String, caret: Int? = nil) -> ProjectMentionHit? {
    let chars = Array(text)
    let at = max(0, min(caret ?? chars.count, chars.count))
    var i = at
    while i > 0, !chars[i - 1].isWhitespace, chars[i - 1] != "@" { i -= 1 }
    guard i > 0, chars[i - 1] == "@" else { return nil }
    let start = i - 1
    if start > 0, !chars[start - 1].isWhitespace { return nil }
    return ProjectMentionHit(start: start, query: String(chars[i ..< at]))
}

public func filterProjectMentions(_ projects: [ProjectRef], query: String) -> [ProjectRef] {
    let q = query.lowercased().trimmingCharacters(in: .whitespacesAndNewlines)
    return projects.filter { p in
        if q.isEmpty { return true }
        let mention = String(projectMention(p, projects: projects).dropFirst())
        return fuzzyMatch(p.projectId, query)
            || fuzzyMatch(p.machineName, query)
            || fuzzyMatch(p.machineId, query)
            || fuzzyMatch(mention, query)
            || p.description.lowercased().contains(q)
    }
}

public func insertProjectMention(_ text: String, start: Int, caret: Int, mention: String) -> (text: String, caret: Int) {
    let chars = Array(text)
    let from = max(0, min(start, chars.count))
    let to = max(from, min(caret, chars.count))
    let token = mention.hasSuffix(" ") ? mention : mention + " "
    let next = String(chars[..<from]) + token + String(chars[to...])
    return (next, from + token.count)
}

private func findMachine(_ projects: [ProjectRef], key: String) -> String? {
    let want = key.lowercased()
    if let hit = projects.first(where: { $0.machineId.lowercased() == want }) { return hit.machineId }
    let named = Set(projects.filter { $0.machineName.lowercased() == want }.map(\.machineId))
    return named.count == 1 ? named.first : nil
}

private func resolveToken(_ token: String, projects: [ProjectRef]) -> ProjectRef? {
    if let slash = token.firstIndex(of: "/"), slash != token.startIndex, token.index(after: slash) != token.endIndex {
        let machineKey = String(token[..<slash])
        let projectId = String(token[token.index(after: slash)...])
        guard let machineId = findMachine(projects, key: machineKey) else { return nil }
        let hits = projects.filter { $0.machineId == machineId && $0.projectId == projectId }
        return hits.count == 1 ? hits[0] : nil
    }
    let hits = projects.filter { $0.projectId == token }
    // 重名时绝不按名字展开成全部环境。
    return hits.count == 1 ? hits[0] : nil
}

private struct MentionMatch {
    var lead: String
    var token: String
    var raw: String
}

private func mentionMatches(_ text: String) -> [(range: Range<String.Index>, match: MentionMatch)] {
    var out: [(Range<String.Index>, MentionMatch)] = []
    var i = text.startIndex
    while i < text.endIndex {
        let ch = text[i]
        let atBoundary = i == text.startIndex || text[text.index(before: i)].isWhitespace
        if ch == "@", atBoundary {
            var j = text.index(after: i)
            while j < text.endIndex, !text[j].isWhitespace, text[j] != "@" { j = text.index(after: j) }
            if j > text.index(after: i) {
                let lead = ""
                let token = String(text[text.index(after: i) ..< j])
                out.append((i ..< j, MentionMatch(lead: lead, token: token, raw: String(text[i ..< j]))))
                i = j
                continue
            }
        }
        i = text.index(after: i)
    }
    return out
}

public func resolveProjectMentions(_ text: String, projects: [ProjectRef]) -> [ProjectRef] {
    var out: [ProjectRef] = []
    var seen = Set<String>()
    for item in mentionMatches(text) {
        guard let hit = resolveToken(item.match.token, projects: projects) else { continue }
        let key = "\(hit.machineId)\0\(hit.projectId)"
        if seen.contains(key) { continue }
        seen.insert(key)
        out.append(hit)
    }
    return out
}

/// 已发送消息：重名引用带上环境名。
public func displayProjectMentions(_ text: String, projects: [ProjectRef]) -> String {
    var result = ""
    var last = text.startIndex
    for item in mentionMatches(text) {
        result += text[last ..< item.range.lowerBound]
        if let hit = resolveToken(item.match.token, projects: projects), projectNameShared(projects, projectId: hit.projectId) {
            result += "@" + projectMentionLabel(hit, projects: projects)
        } else {
            result += item.match.raw
        }
        last = item.range.upperBound
    }
    result += text[last...]
    return result
}

import Foundation

/// 带上下文的智能语音输入：WAV、上下文裁剪、百炼请求。Port of @hermesh/core voice.ts.

public let voiceSampleRate = 16_000
public let voiceMaxTurnChars = 400
public let voiceDefaultModel = "qwen-audio-3.1-asr-flash"

public struct VoiceTurn: Equatable, Sendable {
    public var user: String
    public var assistant: String
    public init(user: String, assistant: String) {
        self.user = user
        self.assistant = assistant
    }
}

public struct VoiceContextInput: Sendable {
    public var includeMeta: Bool
    public var includeTurns: Bool
    public var glossary: [String]
    public var project: String
    public var branch: String
    public var agent: String
    public var workspace: String
    public var title: String
    public var skills: [String]
    public var turns: [VoiceTurn]
    public init(
        includeMeta: Bool = true,
        includeTurns: Bool = true,
        glossary: [String] = [],
        project: String = "",
        branch: String = "",
        agent: String = "",
        workspace: String = "",
        title: String = "",
        skills: [String] = [],
        turns: [VoiceTurn] = []
    ) {
        self.includeMeta = includeMeta
        self.includeTurns = includeTurns
        self.glossary = glossary
        self.project = project
        self.branch = branch
        self.agent = agent
        self.workspace = workspace
        self.title = title
        self.skills = skills
        self.turns = turns
    }
}

public struct VoiceMessage: Sendable, Equatable {
    public var role: String
    public var kind: String
    public var text: String
    public init(role: String, kind: String, text: String) {
        self.role = role
        self.kind = kind
        self.text = text
    }
}

public struct VoiceBuiltContext: Sendable {
    public var messages: [VoiceMessage]
    public var vocabulary: [String: Int]
    public init(messages: [VoiceMessage] = [], vocabulary: [String: Int] = [:]) {
        self.messages = messages
        self.vocabulary = vocabulary
    }
}

public func parseGlossary(_ raw: String) -> [String] {
    var seen = Set<String>()
    var out: [String] = []
    for part in raw.split(whereSeparator: { $0 == "\n" || $0 == "," || $0 == "，" }) {
        let term = part.trimmingCharacters(in: .whitespacesAndNewlines)
        if term.isEmpty || seen.contains(term) { continue }
        seen.insert(term)
        out.append(term)
    }
    return out
}

public func parseLanguageHints(_ raw: String) -> [String] {
    var out: [String] = []
    for part in raw.split(whereSeparator: { $0 == "," || $0 == " " || $0 == "，" }) {
        let code = part.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard code.range(of: "^[a-z]{2,3}$", options: .regularExpression) != nil, !out.contains(code) else { continue }
        out.append(code)
        if out.count == 4 { break }
    }
    return out.isEmpty ? ["zh", "en"] : out
}

public func bailianEndpoint(region: String, workspaceId: String, customEndpoint: String) -> String {
    let custom = customEndpoint.trimmingCharacters(in: .whitespacesAndNewlines)
    if !custom.isEmpty { return custom }
    let id = workspaceId.trimmingCharacters(in: .whitespacesAndNewlines)
    let host = region == "ap-southeast-1" ? "ap-southeast-1" : "cn-beijing"
    return "https://\(id).\(host).maas.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation"
}

public func clipTurn(user: String, assistant: String) -> VoiceTurn {
    let u = user.trimmingCharacters(in: .whitespacesAndNewlines)
    let a = assistant.trimmingCharacters(in: .whitespacesAndNewlines)
    if u.count + a.count <= voiceMaxTurnChars { return VoiceTurn(user: u, assistant: a) }
    if u.count >= voiceMaxTurnChars { return VoiceTurn(user: String(u.prefix(voiceMaxTurnChars)), assistant: "") }
    return VoiceTurn(user: u, assistant: String(a.prefix(voiceMaxTurnChars - u.count)))
}

public func buildVoiceContext(_ input: VoiceContextInput) -> VoiceBuiltContext {
    var vocabulary: [String: Int] = [:]
    func add(_ term: String) {
        let t = term.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, t.count <= 64 else { return }
        if vocabulary.count >= 200 && vocabulary[t] == nil { return }
        vocabulary[t] = 5
    }
    for term in input.glossary { add(term) }
    if input.includeMeta {
        add(input.project)
        for skill in input.skills { add(skill) }
    }

    var lines: [String] = []
    if !input.glossary.isEmpty { lines.append("Glossary: \(input.glossary.joined(separator: ", "))") }
    if input.includeMeta {
        if !input.project.isEmpty { lines.append("Project: \(input.project)") }
        if !input.branch.isEmpty { lines.append("Branch: \(input.branch)") }
        if !input.agent.isEmpty { lines.append("Agent: \(input.agent)") }
        if !input.workspace.isEmpty { lines.append("Workspace: \(input.workspace)") }
        if !input.title.isEmpty { lines.append("Title: \(input.title)") }
        let skills = input.skills.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        if !skills.isEmpty { lines.append("Skills: \(skills.joined(separator: ", "))") }
    }
    var messages: [VoiceMessage] = []
    let domain = String(lines.joined(separator: "\n").prefix(voiceMaxTurnChars))
    if !domain.isEmpty {
        messages.append(VoiceMessage(role: "user", kind: "input_text", text: domain))
    }
    if input.includeTurns {
        for turn in input.turns.suffix(3) {
            let clipped = clipTurn(user: turn.user, assistant: turn.assistant)
            if clipped.user.isEmpty && clipped.assistant.isEmpty { continue }
            if !clipped.user.isEmpty {
                messages.append(VoiceMessage(role: "user", kind: "input_text", text: clipped.user))
            }
            if !clipped.assistant.isEmpty {
                messages.append(VoiceMessage(role: "assistant", kind: "text", text: clipped.assistant))
            }
        }
    }
    return VoiceBuiltContext(messages: capVoiceMessages(messages), vocabulary: vocabulary)
}

public func capVoiceMessages(_ messages: [VoiceMessage]) -> [VoiceMessage] {
    var kept = messages
    func count(_ role: String) -> Int { kept.filter { $0.role == role }.count }
    while (count("user") > 5 || count("assistant") > 5) && !kept.isEmpty {
        kept.removeFirst()
        if kept.first?.role == "assistant" { kept.removeFirst() }
    }
    while kept.first?.role == "assistant" { kept.removeFirst() }
    return kept
}

public func turnsFromTranscript(_ items: [TranscriptItem]) -> [VoiceTurn] {
    var turns: [VoiceTurn] = []
    var pending = ""
    for item in items {
        switch item {
        case .user(_, let text, _, _, _, _, _, _, _):
            if !pending.isEmpty { turns.append(VoiceTurn(user: pending, assistant: "")) }
            pending = text
        case .agent(_, let text, _):
            if !pending.isEmpty {
                turns.append(VoiceTurn(user: pending, assistant: text))
                pending = ""
            }
        default:
            break
        }
    }
    if !pending.isEmpty { turns.append(VoiceTurn(user: pending, assistant: "")) }
    return turns
}

public func encodeWavPcm16Mono(_ samples: [Int16], sampleRate: Int = voiceSampleRate) -> Data {
    let dataBytes = samples.count * 2
    var data = Data(count: 44 + dataBytes)
    data.replaceSubrange(0..<4, with: Array("RIFF".utf8))
    writeU32(&data, 4, UInt32(36 + dataBytes))
    data.replaceSubrange(8..<12, with: Array("WAVE".utf8))
    data.replaceSubrange(12..<16, with: Array("fmt ".utf8))
    writeU32(&data, 16, 16)
    writeU16(&data, 20, 1)
    writeU16(&data, 22, 1)
    writeU32(&data, 24, UInt32(sampleRate))
    writeU32(&data, 28, UInt32(sampleRate * 2))
    writeU16(&data, 32, 2)
    writeU16(&data, 34, 16)
    data.replaceSubrange(36..<40, with: Array("data".utf8))
    writeU32(&data, 40, UInt32(dataBytes))
    var o = 44
    for s in samples {
        writeU16(&data, o, UInt16(bitPattern: s))
        o += 2
    }
    return data
}

public func silentWav(ms: Int = 200) -> Data {
    let n = max(1, voiceSampleRate * ms / 1000)
    return encodeWavPcm16Mono(Array(repeating: 0, count: n))
}

public func serializeBailianRequest(
    wav: Data,
    context: VoiceBuiltContext,
    keepDialect: Bool,
    languageHints: [String],
    model: String
) -> [String: Any] {
    var messages: [[String: Any]] = context.messages.map { msg in
        ["role": msg.role, "content": [["type": msg.kind, "text": msg.text]]]
    }
    let uri = "data:audio/wav;base64," + wav.base64EncodedString()
    messages.append(["role": "user", "content": [["type": "input_audio", "input_audio": ["data": uri]]]])
    var parameters: [String: Any] = [
        "format": "wav",
        "sample_rate": "16000",
        "keep_dialect": keepDialect,
    ]
    if !languageHints.isEmpty { parameters["language_hints"] = Array(languageHints.prefix(4)) }
    if !context.vocabulary.isEmpty { parameters["vocabulary"] = context.vocabulary }
    return [
        "model": model.isEmpty ? voiceDefaultModel : model,
        "input": ["messages": messages],
        "parameters": parameters,
    ]
}

public func parseBailianResponse(_ body: Any) throws -> String {
    let root = body as? [String: Any] ?? [:]
    let output = root["output"] as? [String: Any] ?? root
    if let text = (output["text"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty { return text }
    if let sentence = output["sentence"] as? [String: Any],
       let text = (sentence["text"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty {
        return text
    }
    if let sentences = output["sentences"] as? [[String: Any]] {
        let joined = sentences.compactMap { $0["text"] as? String }.joined().trimmingCharacters(in: .whitespacesAndNewlines)
        if !joined.isEmpty { return joined }
    }
    throw VoiceError.empty
}

public func parseBailianError(status: Int, body: Any) -> String {
    let root = body as? [String: Any] ?? [:]
    let err = root["error"] as? [String: Any]
    let code = (root["code"] as? String) ?? (err?["code"] as? String) ?? ""
    let message = (root["message"] as? String) ?? (err?["message"] as? String) ?? (root["msg"] as? String) ?? ""
    if !code.isEmpty || !message.isEmpty { return [code, message].filter { !$0.isEmpty }.joined(separator: ": ") }
    return "HTTP \(status)"
}

public enum VoiceError: Error, LocalizedError, Sendable {
    case empty
    case message(String)
    public var errorDescription: String? {
        switch self {
        case .empty: return "empty transcript"
        case .message(let s): return s
        }
    }
}

public protocol VoiceTranscribing: Sendable {
    func transcribe(wav: Data, context: VoiceBuiltContext, keepDialect: Bool, languageHints: [String], model: String) async throws -> String
}

public struct BailianVoiceProvider: VoiceTranscribing {
    public var region: String
    public var workspaceId: String
    public var apiKey: String
    public var customEndpoint: String
    public var model: String

    public init(region: String, workspaceId: String, apiKey: String, customEndpoint: String, model: String) {
        self.region = region
        self.workspaceId = workspaceId
        self.apiKey = apiKey
        self.customEndpoint = customEndpoint
        self.model = model
    }

    public func transcribe(wav: Data, context: VoiceBuiltContext, keepDialect: Bool, languageHints: [String], model: String) async throws -> String {
        if customEndpoint.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && workspaceId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            throw VoiceError.message("Workspace ID is required")
        }
        if apiKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            throw VoiceError.message("API key is required")
        }
        guard let url = URL(string: bailianEndpoint(region: region, workspaceId: workspaceId, customEndpoint: customEndpoint)) else {
            throw VoiceError.message("Invalid endpoint")
        }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("Bearer \(apiKey.trimmingCharacters(in: .whitespacesAndNewlines))", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONSerialization.data(withJSONObject: serializeBailianRequest(
            wav: wav,
            context: context,
            keepDialect: keepDialect,
            languageHints: languageHints,
            model: model.isEmpty ? self.model : model
        ))
        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        let body = (try? JSONSerialization.jsonObject(with: data)) ?? ["message": String(decoding: data.prefix(200), as: UTF8.self)]
        if !(200..<300).contains(status) { throw VoiceError.message(parseBailianError(status: status, body: body)) }
        if let dict = body as? [String: Any], dict["output"] == nil, dict["code"] != nil {
            throw VoiceError.message(parseBailianError(status: status, body: body))
        }
        return try parseBailianResponse(body)
    }
}

private func writeU16(_ data: inout Data, _ offset: Int, _ value: UInt16) {
    var v = value.littleEndian
    withUnsafeBytes(of: &v) { data.replaceSubrange(offset..<(offset + 2), with: $0) }
}

private func writeU32(_ data: inout Data, _ offset: Int, _ value: UInt32) {
    var v = value.littleEndian
    withUnsafeBytes(of: &v) { data.replaceSubrange(offset..<(offset + 4), with: $0) }
}

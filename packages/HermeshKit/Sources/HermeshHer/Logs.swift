import Foundation

// Her 日志页的投影，和对话的 HerSession 分开。规则与 packages/her-client/src/logs.ts 相同：
// 思考、工具参数和进度原样留下，只丢掉 text_delta；子代理只收已经转发的工具事件。

public struct LogRow: Equatable, Sendable, Identifiable {
    public var id: String
    public var seq: Int
    /// 0：快照里还没有时间。毫秒。
    public var ts: Double
    public var type: String
    public var sessionId: String
    public var summary: String
    public var body: String
    public var live: Bool
    /// 脚本里的调用挂在这条 run_code 下面。聊天转录不收这些行。
    public var parentCallId: String?

    public init(id: String, seq: Int = 0, ts: Double = 0, type: String, sessionId: String, summary: String, body: String, live: Bool = false, parentCallId: String? = nil) {
        self.id = id
        self.seq = seq
        self.ts = ts
        self.type = type
        self.sessionId = sessionId
        self.summary = summary
        self.body = body
        self.live = live
        self.parentCallId = parentCallId
    }
}

public struct LogBook: Equatable, Sendable {
    public static let ring = 2000
    public static let types = ["thinking", "tool", "progress", "task", "error", "approval", "compaction", "mcp", "agent"]

    public var rows: [LogRow]
    public var sessionId: String
    public var before: String?
    public var seenSeq: Int
    public var toolAt: [String: String]

    public static let empty = LogBook(rows: [], sessionId: "", before: nil, seenSeq: 0, toolAt: [:])

    public init(rows: [LogRow], sessionId: String, before: String?, seenSeq: Int, toolAt: [String: String]) {
        self.rows = rows
        self.sessionId = sessionId
        self.before = before
        self.seenSeq = seenSeq
        self.toolAt = toolAt
    }

    /// 快照种下「现在」和最近一段 transcript。
    public static func seeded(_ snapshot: JSON) -> LogBook {
        let sessionId = snapshot["session"]["session_id"].string ?? ""
        var rows: [LogRow] = []
        transcript(snapshot["transcript"]["items"], sessionId, false, &rows)
        for server in snapshot["mcp_servers"].array ?? [] {
            let name = server["server"].string ?? ""
            upsert(&rows, LogRow(
                id: "mcp:\(sessionId):\(name)", type: "mcp", sessionId: sessionId,
                summary: "\(name) \(server["state"].string ?? "")",
                body: server["error"].string ?? ((server["tools"].int ?? 0) > 0 ? "\(server["tools"].int ?? 0) tools" : ""),
                live: server["state"].string == "starting"
            ))
        }
        for agent in snapshot["agents"].array ?? [] {
            agentRows(agent, parent: sessionId, &rows)
        }
        taskRows(snapshot["active_task"], sessionId, toolsOnly: false, &rows)
        return LogBook(rows: trim(rows), sessionId: sessionId, before: snapshot["transcript"]["before"].string, seenSeq: snapshot["last_seq"].int ?? 0, toolAt: [:])
    }

    /// 冷连接上的一条事件。已经进过快照的 seq 丢掉。
    public func applied(_ event: JSON) -> LogBook {
        guard !sessionId.isEmpty, let seq = event["seq"].int, seq > seenSeq else { return self }
        var copy = self
        copy.seenSeq = seq
        project(event, sessionId: sessionId, seq: seq, ts: event["ts"].number ?? 0, &copy.rows, &copy.toolAt)
        copy.rows = Self.trim(copy.rows)
        return copy
    }

    /// 更早的 transcript 插到前面。放不下这一页时清掉游标，避免从缺口后面接着读。
    public func prepended(_ page: JSON) -> LogBook {
        guard !sessionId.isEmpty else { return self }
        var older: [LogRow] = []
        transcript(page["items"], sessionId, false, &older)
        let have = Set(rows.map(\.id))
        let fresh = older.filter { !have.contains($0.id) }
        let room = Self.ring - rows.count
        if room <= 0 { return LogBook(rows: rows, sessionId: sessionId, before: nil, seenSeq: seenSeq, toolAt: toolAt) }
        if fresh.count > room {
            let take = Array(fresh.suffix(room))
            return LogBook(rows: take + rows, sessionId: sessionId, before: nil, seenSeq: seenSeq, toolAt: toolAt)
        }
        return LogBook(rows: fresh + rows, sessionId: sessionId, before: page["before"].string, seenSeq: seenSeq, toolAt: toolAt)
    }

    /// 导出成纯文本。warning 由界面写上。
    public static func format(_ rows: [LogRow], warning: String?) -> String {
        let head = warning.map { "# \($0)\n\n" } ?? ""
        let blocks = rows.map { r -> String in
            let when = r.ts > 0 ? iso(r.ts) : "-"
            let seq = r.seq > 0 ? String(r.seq) : "-"
            let line = "\(seq)\t\(when)\t\(r.type)\t\(r.sessionId)\t\(r.summary)"
            if r.body.isEmpty { return line }
            return line + "\n" + r.body.split(separator: "\n", omittingEmptySubsequences: false).map { "  \($0)" }.joined(separator: "\n")
        }
        return head + blocks.joined(separator: "\n\n") + (blocks.isEmpty ? "" : "\n")
    }
}

private let bodyCap = 32_000
private let progressCap = 16 * 1024

private func iso(_ ms: Double) -> String {
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return f.string(from: Date(timeIntervalSince1970: ms / 1000))
}

private func clip(_ s: String, _ n: Int) -> String {
    guard s.count > n else { return s }
    return String(s.prefix(n)) + "\n…[truncated]"
}

private func oneLine(_ s: String) -> String {
    let line = s.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.first { !$0.isEmpty } ?? ""
    return line.count > 160 ? String(line.prefix(159)) + "…" : String(line)
}

private func pretty(_ j: JSON) -> String {
    if let s = j.string { return s }
    let p = j.prettyObjectString
    if !p.isEmpty { return p }
    if j.number != nil || j.bool != nil { return String(decoding: j.data(), as: UTF8.self) }
    return ""
}

private func textOf(_ content: JSON) -> String {
    (content.array ?? []).compactMap { $0["type"].string == "text" ? $0["text"].string : nil }.joined(separator: "\n")
}

private func mergeText(_ body: String, _ extra: String, cap: Int = bodyCap) -> String {
    if extra.isEmpty || body.hasSuffix(extra) { return body }
    return clip(body.isEmpty ? extra : body + "\n" + extra, cap)
}

private func upsert(_ rows: inout [LogRow], _ row: LogRow) {
    if let i = rows.firstIndex(where: { $0.id == row.id }) { rows[i] = row } else { rows.append(row) }
}

private func trim(_ rows: [LogRow]) -> [LogRow] {
    rows.count > LogBook.ring ? Array(rows.suffix(LogBook.ring)) : rows
}

private func forwardedTool(_ type: String?) -> Bool {
    type == "tool_started" || type == "tool_running" || type == "tool_completed"
}

private func transcript(_ items: JSON, _ sessionId: String, _ toolsOnly: Bool, _ rows: inout [LogRow]) {
    for item in items.array ?? [] {
        switch item["type"].string {
        case "message":
            let message = item["message"]
            if toolsOnly {
                if message["role"].string == "assistant" {
                    let calls: JSON = .array((message["content"].array ?? []).filter { $0["type"].string == "tool_call" })
                    if calls.array?.isEmpty != false { continue }
                    guard case .object(var fields) = message else { continue }
                    fields["content"] = calls
                    applyMessage(.object(fields), sessionId, item["message_id"].string ?? "", &rows)
                } else if message["role"].string == "tool_result" {
                    applyMessage(message, sessionId, item["message_id"].string ?? "", &rows)
                }
            } else {
                applyMessage(message, sessionId, item["message_id"].string ?? "", &rows)
            }
        case "tool_result":
            // transcript 里的结果没有 role，不能走消息那条分支。
            applyToolResult(item["result"], sessionId, item["call_id"].string ?? "", &rows)
        case "task_end" where !toolsOnly:
            let failed = item["outcome"].string == "failed"
            let detail = item["error"]["message"].string ?? item["reason"].string ?? item["outcome"].string ?? ""
            upsert(&rows, LogRow(
                id: "task:\(sessionId):\(item["task_id"].string ?? ""):end",
                ts: item["ts"].number ?? 0,
                type: failed ? "error" : "task",
                sessionId: sessionId,
                summary: oneLine(detail).isEmpty ? (item["outcome"].string ?? "") : oneLine(detail),
                body: item["error"].isNull ? detail : "\(item["error"]["kind"].string ?? ""): \(item["error"]["message"].string ?? "")"
            ))
        default:
            break
        }
    }
}

private func applyToolResult(_ message: JSON, _ sessionId: String, _ messageId: String, _ rows: inout [LogRow]) {
    let callId = message["call_id"].string ?? messageId
    let id = "tool:\(sessionId):\(callId)"
    let prev = rows.first { $0.id == id }
    upsert(&rows, LogRow(
        id: id, ts: message["ts"].number ?? prev?.ts ?? 0, type: "tool", sessionId: sessionId,
        summary: prev?.summary ?? message["tool_name"].string ?? callId,
        body: mergeText(prev?.body ?? "", textOf(message["content"])), live: false,
        parentCallId: prev?.parentCallId
    ))
    expandScriptCalls(message["details"], sessionId, callId, message["ts"].number ?? prev?.ts ?? 0, &rows)
}

/// run_code 的 details.script_calls。重开日志页时从这里展开子行。
private func expandScriptCalls(_ details: JSON, _ sessionId: String, _ parent: String, _ ts: Double, _ rows: inout [LogRow]) {
    for call in details["script_calls"].array ?? [] {
        guard let child = call["call_id"].string, !child.isEmpty else { continue }
        let id = "tool:\(sessionId):\(child)"
        let had = rows.first { $0.id == id }
        upsert(&rows, LogRow(
            id: id, seq: had?.seq ?? 0, ts: had?.ts ?? ts, type: "tool", sessionId: sessionId,
            summary: had?.summary ?? call["name"].string ?? child,
            body: mergeText(had?.body ?? "", call["output"].string ?? ""),
            live: false, parentCallId: parent
        ))
    }
}

private func parentId(_ event: JSON, _ prev: LogRow?) -> String? {
    if let id = event["parent_call_id"].string, !id.isEmpty { return id }
    return prev?.parentCallId
}

private func applyMessage(_ message: JSON, _ sessionId: String, _ messageId: String, _ rows: inout [LogRow]) {
    let role = message["role"].string
    if role == "user" { return }
    if role == "tool_result" {
        applyToolResult(message, sessionId, messageId, &rows)
        return
    }
    let blocks = message["content"].array ?? []
    let thoughts = blocks.filter { $0["type"].string == "thinking" }
    if !thoughts.isEmpty {
        let redacted = thoughts.allSatisfy { $0["redacted"].bool == true }
        let text = thoughts.compactMap { $0["text"].string }.filter { !$0.isEmpty }.joined(separator: "\n\n")
        let id = "think:\(sessionId):\(messageId)"
        let prev = rows.first { $0.id == id }
        upsert(&rows, LogRow(
            id: id, seq: prev?.seq ?? 0, ts: message["ts"].number ?? prev?.ts ?? 0, type: "thinking", sessionId: sessionId,
            summary: redacted ? "withheld" : (oneLine(text).isEmpty ? "…" : oneLine(text)),
            body: redacted ? "" : text, live: false
        ))
    }
    for block in blocks where block["type"].string == "tool_call" {
        let callId = block["id"].string ?? ""
        let id = "tool:\(sessionId):\(callId)"
        let prev = rows.first { $0.id == id }
        let body = pretty(block["arguments"])
        upsert(&rows, LogRow(
            id: id, seq: prev?.seq ?? 0, ts: message["ts"].number ?? 0, type: "tool", sessionId: sessionId,
            summary: (prev?.summary != nil && prev?.summary != block["name"].string) ? prev!.summary : (block["name"].string ?? callId),
            body: (prev != nil && prev?.live == false) ? prev!.body : (body.isEmpty ? (prev?.body ?? "") : body),
            live: prev?.live ?? false
        ))
    }
    if !message["error"].isNull, let msg = message["error"]["message"].string {
        upsert(&rows, LogRow(
            id: "err:\(sessionId):msg:\(messageId)", ts: message["ts"].number ?? 0, type: "error", sessionId: sessionId,
            summary: oneLine(msg).isEmpty ? (message["error"]["kind"].string ?? "error") : oneLine(msg), body: msg
        ))
    }
}

private func taskRows(_ task: JSON, _ sessionId: String, toolsOnly: Bool, _ rows: inout [LogRow]) {
    guard !task.isNull else { return }
    let messageId = task["streaming"]["message_id"].string ?? ""
    if !toolsOnly, !messageId.isEmpty {
        for block in task["streaming"]["blocks"].array ?? [] {
            if block["type"].string == "thinking", let text = block["text"].string, !text.isEmpty {
                upsert(&rows, LogRow(
                    id: "think:\(sessionId):\(messageId)", type: "thinking", sessionId: sessionId,
                    summary: oneLine(text).isEmpty ? "…" : oneLine(text), body: text, live: true
                ))
            } else if block["type"].string == "tool_call" {
                let callId = block["call_id"].string ?? ""
                let id = "tool:\(sessionId):\(callId)"
                let prev = rows.first { $0.id == id }
                let args = block["args_json"].string ?? ""
                upsert(&rows, LogRow(
                    id: id, seq: prev?.seq ?? 0, type: "tool", sessionId: sessionId,
                    summary: prev?.summary ?? block["name"].string ?? callId,
                    body: args.isEmpty ? (prev?.body ?? "") : args, live: true
                ))
            }
        }
    }
    for tool in task["tools"].array ?? [] {
        let callId = tool["call_id"].string ?? ""
        let id = "tool:\(sessionId):\(callId)"
        let prev = rows.first { $0.id == id }
        let args = pretty(tool["args"])
        upsert(&rows, LogRow(
            id: id, seq: prev?.seq ?? 0, type: "tool", sessionId: sessionId,
            summary: tool["title"].string ?? tool["name"].string ?? callId,
            body: args.isEmpty ? (prev?.body ?? "") : args, live: tool["running"].bool == true
        ))
        if let tail = tool["progress_tail"].string, !tail.isEmpty {
            upsert(&rows, LogRow(
                id: "prog:\(sessionId):\(callId)", type: "progress", sessionId: sessionId,
                summary: oneLine(tail).isEmpty ? "…" : oneLine(tail), body: clip(tail, progressCap),
                live: tool["running"].bool == true
            ))
        }
    }
    if !toolsOnly {
        for approval in task["approvals"].array ?? [] {
            let callId = approval["call_id"].string ?? ""
            let summary = approval["summary"].string ?? approval["name"].string ?? ""
            upsert(&rows, LogRow(
                id: "approval:\(sessionId):\(callId)", type: "approval", sessionId: sessionId,
                summary: oneLine(summary).isEmpty ? (approval["name"].string ?? "") : oneLine(summary),
                body: [approval["summary"].string, approval["reason"].string, pretty(approval["args"])].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n"),
                live: true
            ))
        }
    }
}

private func agentRows(_ agent: JSON, parent: String, _ rows: inout [LogRow]) {
    let id = agent["agent_id"].string ?? ""
    var nested: [LogRow] = []
    transcript(agent["transcript"]["items"], id, true, &nested)
    for row in nested { upsert(&rows, row) }
    taskRows(agent["active_task"], id, toolsOnly: true, &rows)
    let detail = [agent["description"].string, agent["summary"].string, agent["error"]["message"].string].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n")
    upsert(&rows, LogRow(
        id: "agent:\(parent):\(id)", ts: agent["since"].number ?? 0, type: "agent", sessionId: id,
        summary: "\(agent["name"].string ?? "") \(agent["status"].string ?? "")",
        body: detail, live: agent["status"].string == "running"
    ))
}

private func project(_ event: JSON, sessionId: String, seq: Int, ts: Double, _ rows: inout [LogRow], _ toolAt: inout [String: String]) {
    let type = event["type"].string
    switch type {
    case "message_delta":
        let delta = event["delta"]
        let messageId = event["message_id"].string ?? ""
        switch delta["type"].string {
        case "text":
            return
        case "thinking":
            let id = "think:\(sessionId):\(messageId)"
            let prev = rows.first { $0.id == id }
            let body = clip((prev?.body ?? "") + (delta["text"].string ?? ""), bodyCap)
            upsert(&rows, LogRow(id: id, seq: seq, ts: ts, type: "thinking", sessionId: sessionId, summary: oneLine(body).isEmpty ? "…" : oneLine(body), body: body, live: true))
        case "tool_call_start":
            let callId = delta["call_id"].string ?? ""
            toolAt["\(sessionId):\(messageId):\(delta["index"].int ?? 0)"] = callId
            let id = "tool:\(sessionId):\(callId)"
            let prev = rows.first { $0.id == id }
            upsert(&rows, LogRow(id: id, seq: seq, ts: ts, type: "tool", sessionId: sessionId, summary: delta["name"].string ?? callId, body: prev?.body ?? "", live: true))
        case "tool_call_args":
            guard let callId = toolAt["\(sessionId):\(messageId):\(delta["index"].int ?? 0)"] else { return }
            let id = "tool:\(sessionId):\(callId)"
            let prev = rows.first { $0.id == id }
            let body = clip((prev?.body ?? "") + (delta["json"].string ?? ""), bodyCap)
            upsert(&rows, LogRow(id: id, seq: seq, ts: ts, type: "tool", sessionId: sessionId, summary: prev?.summary ?? callId, body: body, live: true))
        default:
            return
        }
    case "message_completed":
        applyMessage(event["message"], sessionId, event["message_id"].string ?? "", &rows)
        let id = "think:\(sessionId):\(event["message_id"].string ?? "")"
        if let i = rows.firstIndex(where: { $0.id == id }) {
            if rows[i].seq == 0 { rows[i].seq = seq }
            if rows[i].ts == 0 { rows[i].ts = ts }
            rows[i].live = false
        }
    case "tool_started":
        let callId = event["call_id"].string ?? ""
        let id = "tool:\(sessionId):\(callId)"
        let prev = rows.first { $0.id == id }
        upsert(&rows, LogRow(id: id, seq: seq, ts: ts, type: "tool", sessionId: sessionId, summary: event["title"].string ?? event["name"].string ?? callId, body: pretty(event["args"]), live: true, parentCallId: parentId(event, prev)))
    case "tool_running":
        let callId = event["call_id"].string ?? ""
        let id = "tool:\(sessionId):\(callId)"
        let prev = rows.first { $0.id == id }
        upsert(&rows, LogRow(id: id, seq: seq, ts: ts, type: "tool", sessionId: sessionId, summary: prev?.summary ?? callId, body: prev?.body ?? "", live: true, parentCallId: parentId(event, prev)))
    case "tool_progress":
        let callId = event["call_id"].string ?? ""
        let id = "prog:\(sessionId):\(callId)"
        let prev = rows.first { $0.id == id }
        let body = clip((prev?.body ?? "") + (event["text"].string ?? ""), progressCap)
        upsert(&rows, LogRow(id: id, seq: seq, ts: ts, type: "progress", sessionId: sessionId, summary: oneLine(body).isEmpty ? "…" : oneLine(body), body: body, live: true, parentCallId: parentId(event, prev)))
    case "tool_completed":
        let callId = event["call_id"].string ?? ""
        let id = "tool:\(sessionId):\(callId)"
        let prev = rows.first { $0.id == id }
        upsert(&rows, LogRow(
            id: id, seq: seq, ts: ts, type: "tool", sessionId: sessionId,
            summary: prev?.summary ?? event["result"]["tool_name"].string ?? callId,
            body: mergeText(prev?.body ?? "", textOf(event["result"]["content"])), live: false,
            parentCallId: parentId(event, prev)
        ))
        if event["parent_call_id"].string?.isEmpty != false {
            expandScriptCalls(event["result"]["details"], sessionId, callId, ts, &rows)
        }
    case "task_started":
        upsert(&rows, LogRow(id: "task:\(sessionId):\(event["task_id"].string ?? ""):started", seq: seq, ts: ts, type: "task", sessionId: sessionId, summary: "started", body: ""))
    case "turn_started":
        let turn = event["turn"].int ?? 0
        upsert(&rows, LogRow(id: "task:\(sessionId):\(event["task_id"].string ?? ""):turn:\(turn)", seq: seq, ts: ts, type: "task", sessionId: sessionId, summary: "turn \(turn)", body: ""))
    case "turn_completed":
        let turn = event["turn"].int ?? 0
        upsert(&rows, LogRow(id: "task:\(sessionId):\(event["task_id"].string ?? ""):turn:\(turn):done", seq: seq, ts: ts, type: "task", sessionId: sessionId, summary: "turn \(turn) completed", body: ""))
    case "task_completed":
        upsert(&rows, LogRow(id: "task:\(sessionId):\(event["task_id"].string ?? ""):completed", seq: seq, ts: ts, type: "task", sessionId: sessionId, summary: event["reason"].string ?? "completed", body: event["last_message"].string ?? ""))
    case "task_interrupted":
        upsert(&rows, LogRow(id: "task:\(sessionId):\(event["task_id"].string ?? ""):interrupted", seq: seq, ts: ts, type: "task", sessionId: sessionId, summary: "interrupted", body: ""))
    case "task_failed":
        let msg = event["error"]["message"].string ?? ""
        upsert(&rows, LogRow(id: "task:\(sessionId):\(event["task_id"].string ?? ""):failed", seq: seq, ts: ts, type: "error", sessionId: sessionId, summary: oneLine(msg).isEmpty ? (event["error"]["kind"].string ?? "error") : oneLine(msg), body: "\(event["error"]["kind"].string ?? ""): \(msg)"))
    case "stream_retry":
        upsert(&rows, LogRow(id: "err:\(sessionId):\(seq)", seq: seq, ts: ts, type: "error", sessionId: sessionId, summary: "retry in \(event["delay_ms"].int ?? 0)ms", body: "\(event["error"]["kind"].string ?? ""): \(event["error"]["message"].string ?? "")"))
    case "warning":
        let msg = event["message"].string ?? ""
        upsert(&rows, LogRow(id: "err:\(sessionId):\(seq)", seq: seq, ts: ts, type: "error", sessionId: sessionId, summary: oneLine(msg).isEmpty ? "warning" : oneLine(msg), body: msg))
    case "model_failover":
        let from = event["from_model"].string ?? ""
        let to = event["to_model"].string ?? ""
        let kind = event["kind"].string ?? "failover"
        let summary = kind == "recover" ? "recover \(from) → \(to)" : "failover \(from) → \(to)"
        var body = "failures=\(event["failures"].int ?? 0)"
        if event["timeout"].bool == true { body += " timeout" }
        if let until = event["cooldown_until_ms"].int, until > 0 { body += " cooldown_until_ms=\(until)" }
        upsert(&rows, LogRow(id: "failover:\(sessionId):\(seq)", seq: seq, ts: ts, type: "task", sessionId: sessionId, summary: summary, body: body))
    case "approval_requested":
        let summary = event["summary"].string ?? event["name"].string ?? ""
        upsert(&rows, LogRow(id: "approval:\(sessionId):\(event["call_id"].string ?? "")", seq: seq, ts: ts, type: "approval", sessionId: sessionId, summary: oneLine(summary).isEmpty ? (event["name"].string ?? "") : oneLine(summary), body: [event["summary"].string, event["reason"].string, pretty(event["args"])].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n"), live: true))
    case "approval_resolved":
        let body = pretty(event["decision"])
        upsert(&rows, LogRow(id: "approval:\(sessionId):\(event["call_id"].string ?? "")", seq: seq, ts: ts, type: "approval", sessionId: sessionId, summary: oneLine(body).isEmpty ? "resolved" : oneLine(body), body: body))
    case "approval_refused":
        let summary = event["reason"].string ?? event["summary"].string ?? "refused"
        upsert(&rows, LogRow(id: "approval:\(sessionId):\(event["call_id"].string ?? "")", seq: seq, ts: ts, type: "approval", sessionId: sessionId, summary: oneLine(summary), body: [event["summary"].string, event["reason"].string].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n")))
    case "compaction_started":
        upsert(&rows, LogRow(id: "compact:\(sessionId):\(seq)", seq: seq, ts: ts, type: "compaction", sessionId: sessionId, summary: event["reason"].string ?? "", body: "", live: true))
    case "compaction_completed":
        let summary = event["summary"].string ?? event["reason"].string ?? ""
        upsert(&rows, LogRow(id: "compact:\(sessionId):\(seq)", seq: seq, ts: ts, type: "compaction", sessionId: sessionId, summary: oneLine(summary), body: event["summary"].string ?? ""))
    case "compaction_failed":
        let msg = event["error"]["message"].string ?? ""
        upsert(&rows, LogRow(id: "compact:\(sessionId):\(seq)", seq: seq, ts: ts, type: "compaction", sessionId: sessionId, summary: oneLine(msg).isEmpty ? (event["reason"].string ?? "") : oneLine(msg), body: "\(event["error"]["kind"].string ?? ""): \(msg)"))
    case "mcp_server_status":
        let name = event["server"].string ?? ""
        upsert(&rows, LogRow(id: "mcp:\(sessionId):\(name)", seq: seq, ts: ts, type: "mcp", sessionId: sessionId, summary: "\(name) \(event["state"].string ?? "")", body: event["error"].string ?? ((event["tools"].int ?? 0) > 0 ? "\(event["tools"].int ?? 0) tools" : ""), live: event["state"].string == "starting"))
    case "agent_started":
        let agent = event["agent_id"].string ?? ""
        upsert(&rows, LogRow(id: "agent:\(sessionId):\(agent)", seq: seq, ts: ts, type: "agent", sessionId: agent, summary: "\(event["name"].string ?? "") running", body: event["description"].string ?? "", live: true))
    case "agent_status":
        let agent = event["agent_id"].string ?? ""
        upsert(&rows, LogRow(id: "agent:\(sessionId):\(agent)", seq: seq, ts: ts, type: "agent", sessionId: agent, summary: "\(event["name"].string ?? "") \(event["status"].string ?? "")", body: [event["summary"].string, event["error"]["message"].string].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n"), live: event["status"].string == "running"))
    case "agent_event":
        guard forwardedTool(event["event"]["type"].string) else { return }
        let agent = event["agent_id"].string ?? ""
        project(event["event"], sessionId: agent, seq: seq, ts: ts, &rows, &toolAt)
    default:
        return
    }
}

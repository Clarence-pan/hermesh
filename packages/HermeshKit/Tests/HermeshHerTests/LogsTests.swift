import Foundation
import Testing
@testable import HermeshHer

private func ev(_ seq: Int, _ fields: JSON) -> JSON {
    var o = fields.object ?? [:]
    o["seq"] = .number(Double(seq))
    o["ts"] = .number(1_700_000_000_000 + Double(seq))
    return .object(o)
}

private let session: JSON = ["session_id": "s", "cwd": "/w", "session_file": "/f", "model": "m", "thinking": "off", "permission_mode": "manual", "context_window": 1000, "archived": false]

private func assistant(_ id: String, _ content: JSON, ts: Double) -> JSON {
    ["type": "message", "message_id": .string(id), "message": ["role": "assistant", "content": content, "provider": "p", "api": "a", "model": "m", "stop_reason": "stop", "ts": .number(ts), "usage": [:]]]
}

@Test func snapshotSeedsStreamingThinkingProgressAndEarlierTurns() {
    let snap: JSON = [
        "last_seq": 4,
        "session": session,
        "transcript": [
            "before": "c0",
            "items": [
                assistant("a1", [["type": "thinking", "text": "plan the edit"], ["type": "tool_call", "id": "c1", "name": "bash", "arguments": ["cmd": "ls"]]], ts: 10),
                ["type": "tool_result", "call_id": "c1", "result": ["call_id": "c1", "tool_name": "bash", "content": [["type": "text", "text": "src\n"]], "is_error": false, "ts": 11]],
                ["type": "task_end", "task_id": "t0", "outcome": "failed", "ts": 12, "error": ["kind": "unknown", "message": "boom", "retryable": false]],
            ],
        ],
        "active_task": [
            "task_id": "t1",
            "turn": 2,
            "streaming": ["message_id": "live", "blocks": [
                ["type": "thinking", "index": 0, "text": "still thinking"],
                ["type": "text", "index": 1, "text": "the reply itself"],
            ]],
            "tools": [["call_id": "c2", "name": "bash", "title": "bash · npm test", "category": "shell", "args": ["cmd": "npm test"], "running": true, "progress_tail": "PASS src\nFAIL one"]],
        ],
    ]
    let book = LogBook.seeded(snap)
    let thinking = book.rows.filter { $0.type == "thinking" }
    #expect(thinking.count == 2)
    #expect(thinking[0].summary == "plan the edit")
    #expect(thinking[0].live == false)
    #expect(thinking[1].summary == "still thinking")
    #expect(thinking[1].live == true)
    #expect(!book.rows.contains { $0.body.contains("the reply itself") })
    let tool = book.rows.first { $0.id == "tool:s:c1" }
    #expect(tool?.body.contains("ls") == true)
    #expect(tool?.body.contains("src") == true)
    #expect(tool?.live == false)
    #expect(book.rows.first { $0.id == "tool:s:c2" }?.summary == "bash · npm test")
    #expect(book.rows.first { $0.id == "prog:s:c2" }?.body.contains("FAIL one") == true)
    #expect(book.rows.first { $0.type == "error" }?.summary == "boom")
    #expect(book.before == "c0")
    #expect(book.seenSeq == 4)
}

@Test func thinkingDeltasCollapseAndTextDeltasAreIgnored() {
    var book = LogBook.seeded(["last_seq": 1, "session": session, "transcript": ["items": []]])
    book = book.applied(ev(2, ["type": "message_delta", "message_id": "m", "delta": ["type": "text", "index": 0, "text": "hello"]]))
    #expect(book.rows.isEmpty)
    book = book.applied(ev(3, ["type": "message_delta", "message_id": "m", "delta": ["type": "thinking", "index": 0, "text": "first "]]))
    book = book.applied(ev(4, ["type": "message_delta", "message_id": "m", "delta": ["type": "thinking", "index": 0, "text": "second"]]))
    #expect(book.rows.count == 1)
    #expect(book.rows[0].body == "first second")
    #expect(book.rows[0].live == true)
    book = book.applied(ev(4, ["type": "message_delta", "message_id": "m", "delta": ["type": "thinking", "index": 0, "text": "again"]]))
    #expect(book.rows[0].body == "first second")
}

@Test func toolArgsProgressAndCompletionStayOnStableRows() {
    var book = LogBook.seeded(["last_seq": 0, "session": session, "transcript": ["items": []]])
    book = book.applied(ev(1, ["type": "message_delta", "message_id": "m", "delta": ["type": "tool_call_start", "index": 1, "call_id": "c", "name": "bash"]]))
    book = book.applied(ev(2, ["type": "message_delta", "message_id": "m", "delta": ["type": "tool_call_args", "index": 1, "json": "{\"cmd\":\"rm "]]))
    book = book.applied(ev(3, ["type": "message_delta", "message_id": "m", "delta": ["type": "tool_call_args", "index": 1, "json": "-rf /tmp\"}"]]))
    book = book.applied(ev(4, ["type": "tool_progress", "call_id": "c", "text": "removing\n"]))
    book = book.applied(ev(5, ["type": "tool_progress", "call_id": "c", "text": "done"]))
    book = book.applied(ev(6, ["type": "tool_completed", "call_id": "c", "result": ["role": "tool_result", "call_id": "c", "tool_name": "bash", "content": [["type": "text", "text": "ok"]], "is_error": false, "ts": 6]]))
    let tool = book.rows.first { $0.id == "tool:s:c" }
    #expect(tool?.live == false)
    #expect(tool?.body.contains("rm -rf /tmp") == true)
    #expect(tool?.body.contains("ok") == true)
    #expect(book.rows.first { $0.type == "progress" }?.body == "removing\ndone")
}

@Test func subAgentRowsAreOnlyForwardedToolEvents() {
    var book = LogBook.seeded(["last_seq": 0, "session": session, "transcript": ["items": []]])
    let nested = ev(9, ["type": "message_delta", "message_id": "am", "delta": ["type": "thinking", "index": 0, "text": "secret plan"]])
    book = book.applied(ev(1, ["type": "agent_event", "agent_id": "ag1", "event": nested]))
    #expect(book.rows.isEmpty)
    book = book.applied(ev(2, ["type": "agent_started", "agent_id": "ag1", "call_id": "spawn", "name": "researcher", "description": "look up", "session_file": "/a"]))
    book = book.applied(ev(3, ["type": "agent_event", "agent_id": "ag1", "event": ev(1, ["type": "tool_started", "call_id": "ac", "name": "read", "title": "read notes.md", "category": "read", "args": ["path": "notes.md"]])]))
    #expect(book.rows.first { $0.type == "tool" }?.sessionId == "ag1")
    #expect(book.rows.first { $0.type == "tool" }?.body.contains("notes.md") == true)
    #expect(!book.rows.contains { $0.body.contains("secret plan") })
}

@Test func exportKeepsFullArgumentsAndTheWarning() {
    var book = LogBook.seeded(["last_seq": 0, "session": session, "transcript": ["items": []]])
    book = book.applied(ev(1, ["type": "tool_started", "call_id": "c", "name": "bash", "title": "bash", "category": "shell", "args": ["cmd": "echo secret-token"]]))
    let text = LogBook.format(book.rows, warning: "This export may contain commands, file contents and secrets.")
    #expect(text.contains("This export may contain commands, file contents and secrets."))
    #expect(text.contains("secret-token"))
    #expect(!text.contains("***"))
}

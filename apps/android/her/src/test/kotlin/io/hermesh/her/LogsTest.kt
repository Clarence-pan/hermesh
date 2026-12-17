package io.hermesh.her

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class LogsTest {
    private fun ev(seq: Int, fields: Map<String, Any?>): JSON = JSON.of(fields + ("seq" to seq) + ("ts" to (1_700_000_000_000L + seq)))

    private val session = mapOf(
        "session_id" to "s",
        "cwd" to "/w",
        "session_file" to "/f",
        "model" to "m",
        "thinking" to "off",
        "permission_mode" to "manual",
        "context_window" to 1000,
        "archived" to false,
    )

    private fun assistant(id: String, content: List<Any?>, ts: Int) = mapOf(
        "type" to "message",
        "message_id" to id,
        "message" to mapOf("role" to "assistant", "content" to content, "provider" to "p", "api" to "a", "model" to "m", "stop_reason" to "stop", "ts" to ts, "usage" to emptyMap<String, Any?>()),
    )

    @Test
    fun snapshotSeedsStreamingThinkingProgressAndEarlierTurns() {
        val snap = JSON.of(
            mapOf(
                "last_seq" to 4,
                "session" to session,
                "transcript" to mapOf(
                    "before" to "c0",
                    "items" to listOf(
                        assistant("a1", listOf(mapOf("type" to "thinking", "text" to "plan the edit"), mapOf("type" to "tool_call", "id" to "c1", "name" to "bash", "arguments" to mapOf("cmd" to "ls"))), 10),
                        mapOf("type" to "tool_result", "call_id" to "c1", "result" to mapOf("call_id" to "c1", "tool_name" to "bash", "content" to listOf(mapOf("type" to "text", "text" to "src\n")), "is_error" to false, "ts" to 11)),
                        mapOf("type" to "task_end", "task_id" to "t0", "outcome" to "failed", "ts" to 12, "error" to mapOf("kind" to "unknown", "message" to "boom", "retryable" to false)),
                    ),
                ),
                "active_task" to mapOf(
                    "task_id" to "t1",
                    "turn" to 2,
                    "streaming" to mapOf(
                        "message_id" to "live",
                        "blocks" to listOf(
                            mapOf("type" to "thinking", "index" to 0, "text" to "still thinking"),
                            mapOf("type" to "text", "index" to 1, "text" to "the reply itself"),
                        ),
                    ),
                    "tools" to listOf(mapOf("call_id" to "c2", "name" to "bash", "title" to "bash · npm test", "category" to "execute", "args" to mapOf("cmd" to "npm test"), "running" to true, "progress_tail" to "PASS src\nFAIL one")),
                ),
            ),
        )
        val book = LogBook.seeded(snap)
        val thinking = book.rows.filter { it.type == "thinking" }
        assertEquals(2, thinking.size)
        assertEquals("plan the edit", thinking[0].summary)
        assertFalse(thinking[0].live)
        assertEquals("still thinking", thinking[1].summary)
        assertTrue(thinking[1].live)
        assertFalse(book.rows.any { it.body.contains("the reply itself") })
        val tool = book.rows.first { it.id == "tool:s:c1" }
        assertTrue(tool.body.contains("ls"))
        assertTrue(tool.body.contains("src"))
        assertFalse(tool.live)
        assertEquals("bash · npm test", book.rows.first { it.id == "tool:s:c2" }.summary)
        assertTrue(book.rows.first { it.id == "prog:s:c2" }.body.contains("FAIL one"))
        assertEquals("boom", book.rows.first { it.type == "error" }.summary)
        assertEquals("c0", book.before)
        assertEquals(4, book.seenSeq)
    }

    @Test
    fun thinkingDeltasCollapseAndTextDeltasAreIgnored() {
        var book = LogBook.seeded(JSON.of(mapOf("last_seq" to 1, "session" to session, "transcript" to mapOf("items" to emptyList<Any>()))))
        book = book.applied(ev(2, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "text", "index" to 0, "text" to "hello"))))
        assertTrue(book.rows.isEmpty())
        book = book.applied(ev(3, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "thinking", "index" to 0, "text" to "first "))))
        book = book.applied(ev(4, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "thinking", "index" to 0, "text" to "second"))))
        assertEquals(1, book.rows.size)
        assertEquals("first second", book.rows[0].body)
        assertTrue(book.rows[0].live)
        book = book.applied(ev(4, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "thinking", "index" to 0, "text" to "again"))))
        assertEquals("first second", book.rows[0].body)
    }

    @Test
    fun toolArgsProgressAndCompletionStayOnStableRows() {
        var book = LogBook.seeded(JSON.of(mapOf("last_seq" to 0, "session" to session, "transcript" to mapOf("items" to emptyList<Any>()))))
        book = book.applied(ev(1, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "tool_call_start", "index" to 1, "call_id" to "c", "name" to "bash"))))
        book = book.applied(ev(2, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "tool_call_args", "index" to 1, "json" to "{\"cmd\":\"rm "))))
        book = book.applied(ev(3, mapOf("type" to "message_delta", "message_id" to "m", "delta" to mapOf("type" to "tool_call_args", "index" to 1, "json" to "-rf /tmp\"}"))))
        book = book.applied(ev(4, mapOf("type" to "tool_progress", "call_id" to "c", "text" to "removing\n")))
        book = book.applied(ev(5, mapOf("type" to "tool_progress", "call_id" to "c", "text" to "done")))
        book = book.applied(ev(6, mapOf("type" to "tool_completed", "call_id" to "c", "result" to mapOf("role" to "tool_result", "call_id" to "c", "tool_name" to "bash", "content" to listOf(mapOf("type" to "text", "text" to "ok")), "is_error" to false, "ts" to 6))))
        val tool = book.rows.first { it.id == "tool:s:c" }
        assertFalse(tool.live)
        assertTrue(tool.body.contains("rm -rf /tmp"))
        assertTrue(tool.body.contains("ok"))
        assertEquals("removing\ndone", book.rows.first { it.type == "progress" }.body)
    }

    @Test
    fun subAgentRowsAreOnlyForwardedToolEvents() {
        var book = LogBook.seeded(JSON.of(mapOf("last_seq" to 0, "session" to session, "transcript" to mapOf("items" to emptyList<Any>()))))
        val nested = ev(9, mapOf("type" to "message_delta", "message_id" to "am", "delta" to mapOf("type" to "thinking", "index" to 0, "text" to "secret plan")))
        book = book.applied(ev(1, mapOf("type" to "agent_event", "agent_id" to "ag1", "event" to nested)))
        assertTrue(book.rows.isEmpty())
        book = book.applied(ev(2, mapOf("type" to "agent_started", "agent_id" to "ag1", "call_id" to "spawn", "name" to "researcher", "description" to "look up", "session_file" to "/a")))
        book = book.applied(ev(3, mapOf("type" to "agent_event", "agent_id" to "ag1", "event" to ev(1, mapOf("type" to "tool_started", "call_id" to "ac", "name" to "read", "title" to "read notes.md", "category" to "read", "args" to mapOf("path" to "notes.md"))))))
        assertEquals("ag1", book.rows.first { it.type == "tool" }.sessionId)
        assertTrue(book.rows.first { it.type == "tool" }.body.contains("notes.md"))
        assertFalse(book.rows.any { it.body.contains("secret plan") })
    }

    @Test
    fun exportKeepsFullArgumentsAndTheWarning() {
        var book = LogBook.seeded(JSON.of(mapOf("last_seq" to 0, "session" to session, "transcript" to mapOf("items" to emptyList<Any>()))))
        book = book.applied(ev(1, mapOf("type" to "tool_started", "call_id" to "c", "name" to "bash", "title" to "bash", "category" to "execute", "args" to mapOf("cmd" to "echo secret-token"))))
        val text = LogBook.format(book.rows, "This export may contain commands, file contents and secrets.")
        assertTrue(text.contains("This export may contain commands, file contents and secrets."))
        assertTrue(text.contains("secret-token"))
        assertFalse(text.contains("***"))
    }
}

package io.hermesh.her

import java.time.Instant

// Her 日志页的投影，和对话的 HerSession 分开。规则与 packages/her-client/src/logs.ts 相同：
// 思考、工具参数和进度原样留下，只丢掉 text_delta；子代理只收已经转发的工具事件。

data class LogRow(
    val id: String,
    val seq: Int = 0,
    val ts: Double = 0.0,
    val type: String,
    val sessionId: String,
    val summary: String,
    val body: String,
    val live: Boolean = false,
    /** 脚本里的调用挂在这条 run_code 下面。聊天转录不收这些行。 */
    val parentCallId: String? = null,
)

data class LogBook(
    val rows: List<LogRow> = emptyList(),
    val sessionId: String = "",
    val before: String? = null,
    val seenSeq: Int = 0,
    val toolAt: Map<String, String> = emptyMap(),
) {
    /** 冷连接上的一条事件。已经进过快照的 seq 丢掉。 */
    fun applied(event: JSON): LogBook {
        val seq = event["seq"].int ?: return this
        if (sessionId.isEmpty() || seq <= seenSeq) return this
        val rows = rows.toMutableList()
        val tools = toolAt.toMutableMap()
        project(event, sessionId, seq, event["ts"].number ?: 0.0, rows, tools)
        return copy(rows = trim(rows), seenSeq = seq, toolAt = tools)
    }

    /** 更早的 transcript 插到前面。放不下这一页时清掉游标。 */
    fun prepended(page: JSON): LogBook {
        if (sessionId.isEmpty()) return this
        val older = mutableListOf<LogRow>()
        transcript(page["items"], sessionId, false, older)
        val have = rows.map { it.id }.toSet()
        val fresh = older.filter { it.id !in have }
        val room = RING - rows.size
        if (room <= 0) return copy(before = null)
        if (fresh.size > room) return copy(rows = fresh.takeLast(room) + rows, before = null)
        return copy(rows = fresh + rows, before = page["before"].string)
    }

    companion object {
        const val RING = 2000
        val TYPES = listOf("thinking", "tool", "progress", "task", "error", "approval", "compaction", "mcp", "agent")

        /** 快照种下「现在」和最近一段 transcript。 */
        fun seeded(snapshot: JSON): LogBook {
            val sessionId = snapshot["session"]["session_id"].string ?: ""
            val rows = mutableListOf<LogRow>()
            transcript(snapshot["transcript"]["items"], sessionId, false, rows)
            for (server in snapshot["mcp_servers"].array.orEmpty()) {
                val name = server["server"].string ?: ""
                val tools = server["tools"].int ?: 0
                rows.upsert(
                    LogRow(
                        id = "mcp:$sessionId:$name",
                        type = "mcp",
                        sessionId = sessionId,
                        summary = "$name ${server["state"].string.orEmpty()}",
                        body = server["error"].string ?: if (tools > 0) "$tools tools" else "",
                        live = server["state"].string == "starting",
                    ),
                )
            }
            for (agent in snapshot["agents"].array.orEmpty()) agentRows(agent, sessionId, rows)
            taskRows(snapshot["active_task"], sessionId, false, rows)
            return LogBook(
                rows = trim(rows),
                sessionId = sessionId,
                before = snapshot["transcript"]["before"].string,
                seenSeq = snapshot["last_seq"].int ?: 0,
            )
        }

        /** 导出成纯文本。warning 由界面写上。 */
        fun format(rows: List<LogRow>, warning: String? = null): String {
            val head = if (warning != null) "# $warning\n\n" else ""
            val blocks = rows.map { r ->
                val whenAt = if (r.ts > 0) Instant.ofEpochMilli(r.ts.toLong()).toString() else "-"
                val seq = if (r.seq > 0) r.seq.toString() else "-"
                val line = "$seq\t$whenAt\t${r.type}\t${r.sessionId}\t${r.summary}"
                if (r.body.isEmpty()) line else line + "\n" + r.body.lineSequence().joinToString("\n") { "  $it" }
            }
            return head + blocks.joinToString("\n\n") + if (blocks.isEmpty()) "" else "\n"
        }
    }
}

private const val BODY_CAP = 32_000
private const val PROGRESS_CAP = 16 * 1024

private fun clip(s: String, n: Int): String = if (s.length <= n) s else s.take(n) + "\n…[truncated]"

private fun oneLine(s: String): String {
    val line = s.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() } ?: ""
    return if (line.length > 160) line.take(159) + "…" else line
}

private fun pretty(j: JSON): String = when {
    j.string != null -> j.string!!
    j.prettyObjectString.isNotEmpty() -> j.prettyObjectString
    j.number != null || j.bool != null -> j.encoded()
    else -> ""
}

private fun textOf(content: JSON): String =
    content.array.orEmpty().mapNotNull { if (it["type"].string == "text") it["text"].string else null }.joinToString("\n")

private fun mergeText(body: String, extra: String, cap: Int = BODY_CAP): String {
    if (extra.isEmpty() || body.endsWith(extra)) return body
    return clip(if (body.isEmpty()) extra else "$body\n$extra", cap)
}

private fun MutableList<LogRow>.upsert(row: LogRow) {
    val i = indexOfFirst { it.id == row.id }
    if (i < 0) add(row) else this[i] = row
}

private fun trim(rows: List<LogRow>): List<LogRow> = if (rows.size > LogBook.RING) rows.takeLast(LogBook.RING) else rows

private fun forwardedTool(type: String?): Boolean = type == "tool_started" || type == "tool_running" || type == "tool_completed"

private fun transcript(items: JSON, sessionId: String, toolsOnly: Boolean, rows: MutableList<LogRow>) {
    for (item in items.array.orEmpty()) {
        when (item["type"].string) {
            "message" -> {
                val message = item["message"]
                if (toolsOnly) {
                    if (message["role"].string == "assistant") {
                        val calls = message["content"].array.orEmpty().filter { it["type"].string == "tool_call" }
                        if (calls.isEmpty()) continue
                        val fields = message.obj.orEmpty().toMutableMap()
                        fields["content"] = JSON.Arr(calls)
                        applyMessage(JSON.Obj(fields), sessionId, item["message_id"].string ?: "", rows)
                    } else if (message["role"].string == "tool_result") {
                        applyMessage(message, sessionId, item["message_id"].string ?: "", rows)
                    }
                } else {
                    applyMessage(message, sessionId, item["message_id"].string ?: "", rows)
                }
            }
            // transcript 里的结果没有 role，不能走消息那条分支。
            "tool_result" -> applyToolResult(item["result"], sessionId, item["call_id"].string ?: "", rows)
            "task_end" -> if (!toolsOnly) {
                val failed = item["outcome"].string == "failed"
                val detail = item["error"]["message"].string ?: item["reason"].string ?: item["outcome"].string ?: ""
                rows.upsert(
                    LogRow(
                        id = "task:$sessionId:${item["task_id"].string.orEmpty()}:end",
                        ts = item["ts"].number ?: 0.0,
                        type = if (failed) "error" else "task",
                        sessionId = sessionId,
                        summary = oneLine(detail).ifEmpty { item["outcome"].string ?: "" },
                        body = if (item["error"].isNull) detail else "${item["error"]["kind"].string.orEmpty()}: ${item["error"]["message"].string.orEmpty()}",
                    ),
                )
            }
        }
    }
}

private fun applyToolResult(message: JSON, sessionId: String, messageId: String, rows: MutableList<LogRow>) {
    val callId = message["call_id"].string ?: messageId
    val id = "tool:$sessionId:$callId"
    val prev = rows.find { it.id == id }
    rows.upsert(
        LogRow(
            id = id,
            ts = message["ts"].number ?: prev?.ts ?: 0.0,
            type = "tool",
            sessionId = sessionId,
            summary = prev?.summary ?: message["tool_name"].string ?: callId,
            body = mergeText(prev?.body ?: "", textOf(message["content"])),
            parentCallId = prev?.parentCallId,
        ),
    )
    expandScriptCalls(message["details"], sessionId, callId, message["ts"].number ?: prev?.ts ?: 0.0, rows)
}

/** run_code 的 details.script_calls。重开日志页时从这里展开子行。 */
private fun expandScriptCalls(details: JSON, sessionId: String, parent: String, ts: Double, rows: MutableList<LogRow>) {
    for (call in details["script_calls"].array ?: emptyList()) {
        val child = call["call_id"].string ?: continue
        if (child.isEmpty()) continue
        val id = "tool:$sessionId:$child"
        val had = rows.find { it.id == id }
        rows.upsert(
            LogRow(
                id = id,
                seq = had?.seq ?: 0,
                ts = had?.ts ?: ts,
                type = "tool",
                sessionId = sessionId,
                summary = had?.summary ?: call["name"].string ?: child,
                body = mergeText(had?.body ?: "", call["output"].string ?: ""),
                parentCallId = parent,
            ),
        )
    }
}

private fun parentId(event: JSON, prev: LogRow?): String? {
    val id = event["parent_call_id"].string
    if (!id.isNullOrEmpty()) return id
    return prev?.parentCallId
}

private fun applyMessage(message: JSON, sessionId: String, messageId: String, rows: MutableList<LogRow>) {
    when (message["role"].string) {
        "user" -> return
        "tool_result" -> {
            applyToolResult(message, sessionId, messageId, rows)
            return
        }
    }
    val blocks = message["content"].array.orEmpty()
    val thoughts = blocks.filter { it["type"].string == "thinking" }
    if (thoughts.isNotEmpty()) {
        val redacted = thoughts.all { it["redacted"].bool == true }
        val text = thoughts.mapNotNull { it["text"].string }.filter { it.isNotEmpty() }.joinToString("\n\n")
        val id = "think:$sessionId:$messageId"
        val prev = rows.find { it.id == id }
        rows.upsert(
            LogRow(
                id = id,
                seq = prev?.seq ?: 0,
                ts = message["ts"].number ?: prev?.ts ?: 0.0,
                type = "thinking",
                sessionId = sessionId,
                summary = if (redacted) "withheld" else oneLine(text).ifEmpty { "…" },
                body = if (redacted) "" else text,
            ),
        )
    }
    for (block in blocks) {
        if (block["type"].string != "tool_call") continue
        val callId = block["id"].string ?: ""
        val id = "tool:$sessionId:$callId"
        val prev = rows.find { it.id == id }
        val body = pretty(block["arguments"])
        val name = block["name"].string ?: callId
        rows.upsert(
            LogRow(
                id = id,
                seq = prev?.seq ?: 0,
                ts = message["ts"].number ?: 0.0,
                type = "tool",
                sessionId = sessionId,
                summary = if (prev?.summary != null && prev.summary != name) prev.summary else name,
                body = if (prev != null && !prev.live) prev.body else body.ifEmpty { prev?.body ?: "" },
                live = prev?.live ?: false,
            ),
        )
    }
    val err = message["error"]["message"].string
    if (err != null) {
        rows.upsert(
            LogRow(
                id = "err:$sessionId:msg:$messageId",
                ts = message["ts"].number ?: 0.0,
                type = "error",
                sessionId = sessionId,
                summary = oneLine(err).ifEmpty { message["error"]["kind"].string ?: "error" },
                body = err,
            ),
        )
    }
}

private fun taskRows(task: JSON, sessionId: String, toolsOnly: Boolean, rows: MutableList<LogRow>) {
    if (task.isNull) return
    val messageId = task["streaming"]["message_id"].string ?: ""
    if (!toolsOnly && messageId.isNotEmpty()) {
        for (block in task["streaming"]["blocks"].array.orEmpty()) {
            if (block["type"].string == "thinking") {
                val text = block["text"].string ?: continue
                if (text.isEmpty()) continue
                rows.upsert(LogRow(id = "think:$sessionId:$messageId", type = "thinking", sessionId = sessionId, summary = oneLine(text).ifEmpty { "…" }, body = text, live = true))
            } else if (block["type"].string == "tool_call") {
                val callId = block["call_id"].string ?: ""
                val id = "tool:$sessionId:$callId"
                val prev = rows.find { it.id == id }
                val args = block["args_json"].string ?: ""
                rows.upsert(LogRow(id = id, seq = prev?.seq ?: 0, type = "tool", sessionId = sessionId, summary = prev?.summary ?: block["name"].string ?: callId, body = args.ifEmpty { prev?.body ?: "" }, live = true))
            }
        }
    }
    for (tool in task["tools"].array.orEmpty()) {
        val callId = tool["call_id"].string ?: ""
        val id = "tool:$sessionId:$callId"
        val prev = rows.find { it.id == id }
        val args = pretty(tool["args"])
        rows.upsert(
            LogRow(
                id = id,
                seq = prev?.seq ?: 0,
                type = "tool",
                sessionId = sessionId,
                summary = tool["title"].string ?: tool["name"].string ?: callId,
                body = args.ifEmpty { prev?.body ?: "" },
                live = tool["running"].bool == true,
            ),
        )
        val tail = tool["progress_tail"].string
        if (!tail.isNullOrEmpty()) {
            rows.upsert(LogRow(id = "prog:$sessionId:$callId", type = "progress", sessionId = sessionId, summary = oneLine(tail).ifEmpty { "…" }, body = clip(tail, PROGRESS_CAP), live = tool["running"].bool == true))
        }
    }
    if (!toolsOnly) {
        for (approval in task["approvals"].array.orEmpty()) {
            val callId = approval["call_id"].string ?: ""
            val summary = approval["summary"].string ?: approval["name"].string ?: ""
            rows.upsert(
                LogRow(
                    id = "approval:$sessionId:$callId",
                    type = "approval",
                    sessionId = sessionId,
                    summary = oneLine(summary).ifEmpty { approval["name"].string ?: "" },
                    body = listOfNotNull(approval["summary"].string, approval["reason"].string, pretty(approval["args"]).ifEmpty { null }).joinToString("\n"),
                    live = true,
                ),
            )
        }
    }
}

private fun agentRows(agent: JSON, parent: String, rows: MutableList<LogRow>) {
    val id = agent["agent_id"].string ?: ""
    val nested = mutableListOf<LogRow>()
    transcript(agent["transcript"]["items"], id, true, nested)
    for (row in nested) rows.upsert(row)
    taskRows(agent["active_task"], id, true, rows)
    val detail = listOfNotNull(agent["description"].string, agent["summary"].string, agent["error"]["message"].string).filter { it.isNotEmpty() }.joinToString("\n")
    rows.upsert(
        LogRow(
            id = "agent:$parent:$id",
            ts = agent["since"].number ?: 0.0,
            type = "agent",
            sessionId = id,
            summary = "${agent["name"].string.orEmpty()} ${agent["status"].string.orEmpty()}",
            body = detail,
            live = agent["status"].string == "running",
        ),
    )
}

private fun project(event: JSON, sessionId: String, seq: Int, ts: Double, rows: MutableList<LogRow>, toolAt: MutableMap<String, String>) {
    when (event["type"].string) {
        "message_delta" -> {
            val delta = event["delta"]
            val messageId = event["message_id"].string ?: ""
            when (delta["type"].string) {
                "text" -> return
                "thinking" -> {
                    val id = "think:$sessionId:$messageId"
                    val prev = rows.find { it.id == id }
                    val body = clip((prev?.body ?: "") + (delta["text"].string ?: ""), BODY_CAP)
                    rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "thinking", sessionId = sessionId, summary = oneLine(body).ifEmpty { "…" }, body = body, live = true))
                }
                "tool_call_start" -> {
                    val callId = delta["call_id"].string ?: ""
                    toolAt["$sessionId:$messageId:${delta["index"].int ?: 0}"] = callId
                    val id = "tool:$sessionId:$callId"
                    val prev = rows.find { it.id == id }
                    rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "tool", sessionId = sessionId, summary = delta["name"].string ?: callId, body = prev?.body ?: "", live = true))
                }
                "tool_call_args" -> {
                    val callId = toolAt["$sessionId:$messageId:${delta["index"].int ?: 0}"] ?: return
                    val id = "tool:$sessionId:$callId"
                    val prev = rows.find { it.id == id }
                    val body = clip((prev?.body ?: "") + (delta["json"].string ?: ""), BODY_CAP)
                    rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "tool", sessionId = sessionId, summary = prev?.summary ?: callId, body = body, live = true))
                }
            }
        }
        "message_completed" -> {
            val messageId = event["message_id"].string ?: ""
            applyMessage(event["message"], sessionId, messageId, rows)
            val i = rows.indexOfFirst { it.id == "think:$sessionId:$messageId" }
            if (i >= 0) {
                val cur = rows[i]
                rows[i] = cur.copy(seq = if (cur.seq == 0) seq else cur.seq, ts = if (cur.ts == 0.0) ts else cur.ts, live = false)
            }
        }
        "tool_started" -> {
            val callId = event["call_id"].string ?: ""
            val id = "tool:$sessionId:$callId"
            val prev = rows.find { it.id == id }
            rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "tool", sessionId = sessionId, summary = event["title"].string ?: event["name"].string ?: callId, body = pretty(event["args"]), live = true, parentCallId = parentId(event, prev)))
        }
        "tool_running" -> {
            val callId = event["call_id"].string ?: ""
            val id = "tool:$sessionId:$callId"
            val prev = rows.find { it.id == id }
            rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "tool", sessionId = sessionId, summary = prev?.summary ?: callId, body = prev?.body ?: "", live = true, parentCallId = parentId(event, prev)))
        }
        "tool_progress" -> {
            val callId = event["call_id"].string ?: ""
            val id = "prog:$sessionId:$callId"
            val prev = rows.find { it.id == id }
            val body = clip((prev?.body ?: "") + (event["text"].string ?: ""), PROGRESS_CAP)
            rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "progress", sessionId = sessionId, summary = oneLine(body).ifEmpty { "…" }, body = body, live = true, parentCallId = parentId(event, prev)))
        }
        "tool_completed" -> {
            val callId = event["call_id"].string ?: ""
            val id = "tool:$sessionId:$callId"
            val prev = rows.find { it.id == id }
            rows.upsert(LogRow(id = id, seq = seq, ts = ts, type = "tool", sessionId = sessionId, summary = prev?.summary ?: event["result"]["tool_name"].string ?: callId, body = mergeText(prev?.body ?: "", textOf(event["result"]["content"])), parentCallId = parentId(event, prev)))
            if (event["parent_call_id"].string.isNullOrEmpty()) expandScriptCalls(event["result"]["details"], sessionId, callId, ts, rows)
        }
        "task_started" -> rows.upsert(LogRow(id = "task:$sessionId:${event["task_id"].string.orEmpty()}:started", seq = seq, ts = ts, type = "task", sessionId = sessionId, summary = "started", body = ""))
        "turn_started" -> {
            val turn = event["turn"].int ?: 0
            rows.upsert(LogRow(id = "task:$sessionId:${event["task_id"].string.orEmpty()}:turn:$turn", seq = seq, ts = ts, type = "task", sessionId = sessionId, summary = "turn $turn", body = ""))
        }
        "turn_completed" -> {
            val turn = event["turn"].int ?: 0
            rows.upsert(LogRow(id = "task:$sessionId:${event["task_id"].string.orEmpty()}:turn:$turn:done", seq = seq, ts = ts, type = "task", sessionId = sessionId, summary = "turn $turn completed", body = ""))
        }
        "task_completed" -> rows.upsert(LogRow(id = "task:$sessionId:${event["task_id"].string.orEmpty()}:completed", seq = seq, ts = ts, type = "task", sessionId = sessionId, summary = event["reason"].string ?: "completed", body = event["last_message"].string ?: ""))
        "task_interrupted" -> rows.upsert(LogRow(id = "task:$sessionId:${event["task_id"].string.orEmpty()}:interrupted", seq = seq, ts = ts, type = "task", sessionId = sessionId, summary = "interrupted", body = ""))
        "task_failed" -> {
            val msg = event["error"]["message"].string ?: ""
            rows.upsert(LogRow(id = "task:$sessionId:${event["task_id"].string.orEmpty()}:failed", seq = seq, ts = ts, type = "error", sessionId = sessionId, summary = oneLine(msg).ifEmpty { event["error"]["kind"].string ?: "error" }, body = "${event["error"]["kind"].string.orEmpty()}: $msg"))
        }
        "stream_retry" -> rows.upsert(LogRow(id = "err:$sessionId:$seq", seq = seq, ts = ts, type = "error", sessionId = sessionId, summary = "retry in ${event["delay_ms"].int ?: 0}ms", body = "${event["error"]["kind"].string.orEmpty()}: ${event["error"]["message"].string.orEmpty()}"))
        "warning" -> {
            val msg = event["message"].string ?: ""
            rows.upsert(LogRow(id = "err:$sessionId:$seq", seq = seq, ts = ts, type = "error", sessionId = sessionId, summary = oneLine(msg).ifEmpty { "warning" }, body = msg))
        }
        "model_failover" -> {
            val from = event["from_model"].string.orEmpty()
            val to = event["to_model"].string.orEmpty()
            val kind = event["kind"].string ?: "failover"
            val summary = if (kind == "recover") "recover $from → $to" else "failover $from → $to"
            val until = event["cooldown_until_ms"].int ?: 0
            val body = buildString {
                append("failures=${event["failures"].int ?: 0}")
                if (event["timeout"].bool == true) append(" timeout")
                if (until > 0) append(" cooldown_until_ms=$until")
            }
            rows.upsert(LogRow(id = "failover:$sessionId:$seq", seq = seq, ts = ts, type = "task", sessionId = sessionId, summary = summary, body = body))
        }
        "approval_requested" -> {
            val summary = event["summary"].string ?: event["name"].string ?: ""
            rows.upsert(LogRow(id = "approval:$sessionId:${event["call_id"].string.orEmpty()}", seq = seq, ts = ts, type = "approval", sessionId = sessionId, summary = oneLine(summary).ifEmpty { event["name"].string ?: "" }, body = listOfNotNull(event["summary"].string, event["reason"].string, pretty(event["args"]).ifEmpty { null }).joinToString("\n"), live = true))
        }
        "approval_resolved" -> {
            val body = pretty(event["decision"])
            rows.upsert(LogRow(id = "approval:$sessionId:${event["call_id"].string.orEmpty()}", seq = seq, ts = ts, type = "approval", sessionId = sessionId, summary = oneLine(body).ifEmpty { "resolved" }, body = body))
        }
        "approval_refused" -> {
            val summary = event["reason"].string ?: event["summary"].string ?: "refused"
            rows.upsert(LogRow(id = "approval:$sessionId:${event["call_id"].string.orEmpty()}", seq = seq, ts = ts, type = "approval", sessionId = sessionId, summary = oneLine(summary), body = listOfNotNull(event["summary"].string, event["reason"].string).filter { it.isNotEmpty() }.joinToString("\n")))
        }
        "compaction_started" -> rows.upsert(LogRow(id = "compact:$sessionId:$seq", seq = seq, ts = ts, type = "compaction", sessionId = sessionId, summary = event["reason"].string ?: "", body = "", live = true))
        "compaction_completed" -> {
            val summary = event["summary"].string ?: event["reason"].string ?: ""
            rows.upsert(LogRow(id = "compact:$sessionId:$seq", seq = seq, ts = ts, type = "compaction", sessionId = sessionId, summary = oneLine(summary), body = event["summary"].string ?: ""))
        }
        "compaction_failed" -> {
            val msg = event["error"]["message"].string ?: ""
            rows.upsert(LogRow(id = "compact:$sessionId:$seq", seq = seq, ts = ts, type = "compaction", sessionId = sessionId, summary = oneLine(msg).ifEmpty { event["reason"].string ?: "" }, body = "${event["error"]["kind"].string.orEmpty()}: $msg"))
        }
        "mcp_server_status" -> {
            val name = event["server"].string ?: ""
            val tools = event["tools"].int ?: 0
            rows.upsert(LogRow(id = "mcp:$sessionId:$name", seq = seq, ts = ts, type = "mcp", sessionId = sessionId, summary = "$name ${event["state"].string.orEmpty()}", body = event["error"].string ?: if (tools > 0) "$tools tools" else "", live = event["state"].string == "starting"))
        }
        "agent_started" -> {
            val agent = event["agent_id"].string ?: ""
            rows.upsert(LogRow(id = "agent:$sessionId:$agent", seq = seq, ts = ts, type = "agent", sessionId = agent, summary = "${event["name"].string.orEmpty()} running", body = event["description"].string ?: "", live = true))
        }
        "agent_status" -> {
            val agent = event["agent_id"].string ?: ""
            rows.upsert(LogRow(id = "agent:$sessionId:$agent", seq = seq, ts = ts, type = "agent", sessionId = agent, summary = "${event["name"].string.orEmpty()} ${event["status"].string.orEmpty()}", body = listOfNotNull(event["summary"].string, event["error"]["message"].string).filter { it.isNotEmpty() }.joinToString("\n"), live = event["status"].string == "running"))
        }
        "agent_event" -> {
            if (!forwardedTool(event["event"]["type"].string)) return
            project(event["event"], event["agent_id"].string ?: "", seq, ts, rows, toolAt)
        }
    }
}

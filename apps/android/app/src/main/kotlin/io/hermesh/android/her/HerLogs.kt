package io.hermesh.android.her

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import io.hermesh.android.ui.Alert
import io.hermesh.android.ui.AlertButton
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.Sym
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.medium
import io.hermesh.android.ui.monospaced
import io.hermesh.android.ui.tap
import io.hermesh.her.LogBook
import io.hermesh.kit.L
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** The log tab: filters, search, pause, copy and export. The page opens the connection only while this tab is on screen. */
@Composable
fun HerLogs(chat: HerChat) {
    val p = colors
    val clip = LocalClipboardManager.current
    var types by remember { mutableStateOf(setOf<String>()) }
    var query by remember { mutableStateOf("") }
    var open by remember { mutableStateOf(setOf<String>()) }
    var picked by remember { mutableStateOf(setOf<String>()) }
    var exporting by remember { mutableStateOf(false) }
    var paused by remember { mutableStateOf(false) }
    var auto by remember { mutableStateOf(false) }
    val q = query.trim().lowercase()
    val rows = chat.logs.rows.filter { row ->
        if (types.isNotEmpty() && row.type !in types) return@filter false
        if (q.isEmpty()) return@filter true
        "${row.type}\n${row.sessionId}\n${row.summary}\n${row.body}".lowercase().contains(q)
    }
    val scroll = rememberScrollState()
    LaunchedEffect(rows.size, paused) {
        if (!paused) {
            auto = true
            scroll.scrollTo(scroll.maxValue)
            auto = false
        }
    }
    LaunchedEffect(scroll) {
        snapshotFlow { scroll.isScrollInProgress to scroll.value }.collect { (moving, _) ->
            if (moving && !auto && scroll.maxValue - scroll.value > 48) paused = true
        }
    }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Field(query, { query = it }, L("Search the log"), style = Type.footnote)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            T(if (paused) L("Resume") else L("Pause log"), style = Type.caption.medium, color = p.accent, modifier = Modifier.tap { paused = !paused })
            T(L("Copy rows"), style = Type.caption.medium, color = if (picked.isEmpty()) p.tertiaryLabel else p.accent, modifier = Modifier.tap(enabled = picked.isNotEmpty()) {
                clip.setText(AnnotatedString(LogBook.format(rows.filter { it.id in picked })))
            })
            T(L("Export log"), style = Type.caption.medium, color = if (chat.logs.rows.isEmpty()) p.tertiaryLabel else p.accent, modifier = Modifier.tap(enabled = chat.logs.rows.isNotEmpty()) { exporting = true })
        }
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            T(L("All"), style = if (types.isEmpty()) Type.caption.medium else Type.caption, color = if (types.isEmpty()) p.label else p.secondaryLabel, modifier = Modifier.tap { types = emptySet() })
            for (type in LogBook.TYPES) {
                val on = type in types
                T(logTypeName(type), style = if (on) Type.caption.medium else Type.caption, color = if (on) p.label else p.secondaryLabel, modifier = Modifier.tap { types = if (on) types - type else types + type })
            }
        }
        chat.logsError?.let { T(it, style = Type.footnote, color = p.orange) }
        Column(
            Modifier.fillMaxWidth().heightIn(max = 480.dp).verticalScroll(scroll),
        ) {
            if (rows.isEmpty()) T(L("Nothing in the log yet."), style = Type.footnote, color = p.secondaryLabel)
            for (row in rows) {
                Row(Modifier.fillMaxWidth().padding(start = if (row.parentCallId != null) 18.dp else 0.dp, top = 6.dp, bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (row.parentCallId != null) T("↳", style = Type.caption, color = p.secondaryLabel)
                    Sym(if (row.id in picked) "checkmark.circle" else "circle", 16.dp, color = if (row.id in picked) p.accent else p.tertiaryLabel, modifier = Modifier.tap(label = row.summary) {
                        picked = if (row.id in picked) picked - row.id else picked + row.id
                    })
                    Column(Modifier.weight(1f).tap { open = if (row.id in open) open - row.id else open + row.id }) {
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                            T(if (row.seq > 0) row.seq.toString() else "—", style = Type.caption, color = p.tertiaryLabel)
                            T(logTime(row.ts), style = Type.caption, color = p.tertiaryLabel)
                            T(logTypeName(row.type), style = Type.caption.medium, color = if (row.live) p.accent else p.secondaryLabel)
                            T(row.sessionId, style = Type.caption, color = p.tertiaryLabel, maxLines = 1)
                        }
                        T(row.summary.ifEmpty { "…" }, style = Type.footnote, color = p.label)
                        if (row.id in open && row.body.isNotEmpty()) {
                            SelectionContainer { T(row.body, style = Type.caption.monospaced, color = p.secondaryLabel) }
                        }
                    }
                }
            }
        }
        if (paused) {
            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                T(L("Back to bottom"), style = Type.caption.medium, color = p.accent, modifier = Modifier.tap { paused = false })
            }
        }
    }
    if (exporting) {
        Alert(
            title = L("Export log"),
            message = L("This export may contain commands, file contents and secrets."),
            dismiss = { exporting = false },
            buttons = listOf(
                AlertButton(L("Cancel"), AlertButton.Role.CANCEL),
                AlertButton(L("Export anyway")) {
                    clip.setText(AnnotatedString(LogBook.format(chat.logs.rows, L("This export may contain commands, file contents and secrets."))))
                },
            ),
        )
    }
}

private fun logTypeName(type: String): String = when (type) {
    "thinking" -> L("Thoughts")
    "tool" -> L("Tool calls")
    "progress" -> L("Tool output")
    "task" -> L("Tasks")
    "error" -> L("Errors")
    "approval" -> L("Approvals")
    "compaction" -> L("Compactions")
    "agent" -> L("Sub-agents")
    "mcp" -> "MCP"
    else -> type
}

private val logClock: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm:ss")

private fun logTime(ts: Double): String {
    if (ts <= 0) return "—"
    return Instant.ofEpochMilli(ts.toLong()).atZone(ZoneId.systemDefault()).format(logClock)
}

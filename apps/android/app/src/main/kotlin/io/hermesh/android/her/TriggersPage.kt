package io.hermesh.android.her

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import io.hermesh.android.LocalModel
import io.hermesh.android.Route
import io.hermesh.android.links.NeedsUpdateView
import io.hermesh.android.ui.BarButton
import io.hermesh.android.ui.ButtonRow
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.LabeledRow
import io.hermesh.android.ui.ListRow
import io.hermesh.android.ui.Page
import io.hermesh.android.ui.PageLoader
import io.hermesh.android.ui.SmallButton
import io.hermesh.android.ui.Switch
import io.hermesh.android.ui.T
import io.hermesh.android.ui.ToggleRow
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.Unavailable
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.section
import io.hermesh.android.ui.tap
import io.hermesh.her.HerBot
import io.hermesh.her.HerMachine
import io.hermesh.her.JSON
import io.hermesh.her.herAnswers
import io.hermesh.her.herEnvironments
import io.hermesh.her.herPick
import io.hermesh.kit.L
import kotlinx.coroutines.launch

// 触发任务：与定时任务并列。定时任务页保持原样。

private data class HerTrigger(val id: String, val name: String, val whenText: String, val state: String, val running: Boolean) {
    companion object {
        fun of(j: JSON): HerTrigger? {
            val id = j["id"].string ?: return null
            return HerTrigger(id, j["name"].string ?: "", j["when"].string ?: "", j["state"].string ?: "active", j["running"].bool ?: false)
        }
    }
}

private data class HerTriggerDetail(
    val summary: HerTrigger,
    val prompt: String,
    val script: String,
    val intervalSecs: Int,
    val mode: String,
    val retries: Int,
) {
    companion object {
        fun of(j: JSON): HerTriggerDetail? {
            val summary = HerTrigger.of(j["summary"]) ?: return null
            return HerTriggerDetail(summary, j["prompt"].string ?: "", j["script"].string ?: "", j["interval_secs"].int ?: 60, j["mode"].string ?: "edge", j["retries"].int ?: 0)
        }
    }
}

@Composable
private fun TriggersPlace(title: String, id: String, content: @Composable (HerChat, HerMachine, HerBot) -> Unit) {
    val model = LocalModel.current
    val m = herPick(herEnvironments(model.machines), model.her.machine)
    if (m == null) {
        Page(title, Modifier.testTag(id)) {
            item { Unavailable("bolt", L("Her isn’t on"), L("Her’s triggers show here once she runs on one of your machines."), Modifier.padding(top = 120.dp)) }
        }
        return
    }
    val chat = model.her.chat(m.machineId, model = model)
    HerConnections(chat, m)
    val bot = chat.bot
    when {
        herAnswers(m.her, "bots/triggers") == false -> Page(title, Modifier.testTag(id)) { item { NeedsUpdateView(m.machineName) } }
        bot != null -> content(chat, m, bot)
        else -> Page(title, Modifier.testTag(id)) {
            item { Box(Modifier.fillMaxWidth().padding(top = 120.dp), contentAlignment = Alignment.Center) { PageLoader(L("Reading the conversation…"), bare = true) } }
        }
    }
}

@Composable
fun TriggersPage() {
    TriggersPlace(L("Triggers"), "triggers") { chat, machine, bot -> TriggersList(chat, machine, bot) }
}

@Composable
private fun TriggersList(chat: HerChat, machine: HerMachine, bot: HerBot) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var triggers by remember { mutableStateOf<List<HerTrigger>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    fun load() {
        scope.launch {
            try {
                val r = chat.call("bots/triggers", JSON.obj("bot_id" to bot.id))
                triggers = (r["triggers"].array ?: emptyList()).mapNotNull(HerTrigger::of)
                error = r["error"].string
            } catch (e: Exception) {
                error = e.message
            }
        }
    }
    LaunchedEffect(bot.id, chat.envUp) { load() }
    val rows = triggers ?: emptyList()
    Page(L("Triggers"), Modifier.testTag("triggers"), trailing = { BarButton("plus", L("New Trigger"), "triggers-new") { model.path = model.path + Route.TriggerNew } }) {
        when {
            error != null -> item { Unavailable("exclamationmark.triangle", L("Triggers Aren’t Available"), error, Modifier.padding(top = 120.dp)) }
            triggers == null -> item { Box(Modifier.fillMaxWidth().padding(top = 120.dp), contentAlignment = Alignment.Center) { PageLoader(L("Reading the conversation…"), bare = true) } }
            rows.isEmpty() -> item {
                Unavailable("bolt", L("No Triggers Yet"), L("Add a check script, and Her wakes when the condition holds."), Modifier.padding(top = 120.dp)) {
                    SmallButton(L("New Trigger"), id = "triggers-new-empty") { model.path = model.path + Route.TriggerNew }
                }
            }
            else -> {
                section("active") { for (t in rows.filter { it.state == "active" }) TriggerRow(chat, bot, t, ::load) }
                val paused = rows.filter { it.state == "paused" }
                if (paused.isNotEmpty()) section("paused", L("Paused")) { for (t in paused) TriggerRow(chat, bot, t, ::load) }
                item {
                    T(L("Triggers run their check script on %@. They don’t run while it is off or asleep.", machine.machineName), Modifier.padding(start = 36.dp, end = 36.dp, top = 16.dp), style = Type.footnote, color = colors.secondaryLabel)
                }
            }
        }
    }
}

@Composable
private fun TriggerRow(chat: HerChat, bot: HerBot, trigger: HerTrigger, onChanged: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    ListRow(Modifier.testTag("trigger-row"), onClick = { model.path = model.path + Route.Trigger(trigger.id) }) {
        Column(Modifier.weight(1f)) {
            T(trigger.name)
            T(trigger.whenText, style = Type.footnote, color = colors.secondaryLabel)
        }
        Box(Modifier.tap(id = "trigger-enabled", label = L("Enabled")) {
            scope.launch {
                try {
                    chat.call("bots/trigger_set_enabled", JSON.obj("bot_id" to bot.id, "trigger_id" to trigger.id, "enabled" to (trigger.state != "active")))
                    onChanged()
                } catch (e: Exception) {
                    model.show(e.message ?: "")
                }
            }
        }) { Switch(trigger.state == "active") }
    }
}

@Composable
fun TriggerPage(triggerID: String) {
    TriggersPlace("", "trigger") { chat, _, bot -> TriggerDetail(chat, bot, triggerID) }
}

@Composable
private fun TriggerDetail(chat: HerChat, bot: HerBot, triggerID: String) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var detail by remember { mutableStateOf<HerTriggerDetail?>(null) }
    fun load() {
        scope.launch {
            detail = runCatching { HerTriggerDetail.of(chat.call("bots/trigger", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID))["trigger"]) }.getOrNull()
        }
    }
    LaunchedEffect(triggerID, chat.envUp) { load() }
    val d = detail
    Page(d?.summary?.name ?: "", Modifier.testTag("trigger")) {
        if (d == null) {
            item { Box(Modifier.fillMaxWidth().padding(top = 120.dp), contentAlignment = Alignment.Center) { PageLoader(L("Reading the conversation…"), bare = true) } }
        } else {
            item {
                ToggleRow(L("Enabled"), d.summary.state == "active", { on ->
                    scope.launch {
                        chat.call("bots/trigger_set_enabled", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID, "enabled" to on))
                        load()
                    }
                }, id = "trigger-enabled")
            }
            item { LabeledRow(L("Interval"), intervalText(d.intervalSecs)) }
            item { LabeledRow(L("Trigger Mode"), L(if (d.mode == "direct") "Direct Trigger" else "Edge Trigger")) }
            item { LabeledRow(L("Error Retries"), d.retries.toString()) }
            item { T(d.script, Modifier.padding(horizontal = 20.dp, vertical = 8.dp), style = Type.footnote) }
            item { T(d.prompt, Modifier.padding(horizontal = 20.dp, vertical = 8.dp)) }
            item {
                ButtonRow(if (d.summary.running) L("Stop") else L("Check Now"), id = "trigger-run-now") {
                    scope.launch {
                        chat.call(if (d.summary.running) "bots/trigger_stop" else "bots/trigger_run_now", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID))
                        load()
                    }
                }
            }
            item { ButtonRow(L("Edit"), id = "trigger-edit") { model.path = model.path + Route.TriggerEdit(triggerID) } }
            item {
                ButtonRow(L("Delete"), id = "trigger-delete") {
                    scope.launch {
                        chat.call("bots/trigger_delete", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID))
                        if (model.path.lastOrNull() == Route.Trigger(triggerID)) model.path = model.path.dropLast(1)
                    }
                }
            }
        }
    }
}

@Composable
fun TriggerFormPage(triggerID: String?) {
    TriggersPlace(L(if (triggerID == null) "New Trigger" else "Edit"), "trigger-form") { chat, _, bot -> TriggerForm(chat, bot, triggerID) }
}

@Composable
private fun TriggerForm(chat: HerChat, bot: HerBot, triggerID: String?) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf("") }
    var prompt by remember { mutableStateOf("") }
    var script by remember { mutableStateOf("exit 1") }
    var interval by remember { mutableIntStateOf(60) }
    var custom by remember { mutableStateOf("") }
    var mode by remember { mutableStateOf("edge") }
    var retries by remember { mutableIntStateOf(2) }
    var bad by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(triggerID) {
        if (triggerID == null) return@LaunchedEffect
        val d = runCatching { HerTriggerDetail.of(chat.call("bots/trigger", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID))["trigger"]) }.getOrNull() ?: return@LaunchedEffect
        name = d.summary.name
        prompt = d.prompt
        script = d.script
        interval = d.intervalSecs
        mode = d.mode
        retries = d.retries
    }
    Page(L(if (triggerID == null) "New Trigger" else "Edit"), Modifier.testTag("trigger-form")) {
        item { Field(name, { name = it }, L("Name"), Modifier.padding(horizontal = 16.dp), id = "trigger-name") }
        item { LabeledRow(L("Interval"), intervalText(interval)) }
        item { Field(custom, { custom = it }, L("Custom, e.g. 45s / 2m"), Modifier.padding(horizontal = 16.dp), id = "trigger-interval") }
        item {
            ButtonRow(L(if (mode == "edge") "Direct Trigger" else "Edge Trigger"), id = "trigger-mode") { mode = if (mode == "edge") "direct" else "edge" }
        }
        item { T(L(if (mode == "direct") "Wakes Her every time the check matches." else "Wakes Her only when the check goes from unmatched to matched."), Modifier.padding(horizontal = 20.dp), style = Type.footnote, color = colors.secondaryLabel) }
        item { LabeledRow(L("Error Retries"), retries.toString()) }
        item {
            ButtonRow("+", id = "trigger-retries-up") { retries = (retries + 1).coerceAtMost(10) }
            ButtonRow("−", id = "trigger-retries-down") { retries = (retries - 1).coerceAtLeast(0) }
        }
        item { Field(script, { script = it }, L("Check Script"), Modifier.padding(horizontal = 16.dp), id = "trigger-script") }
        item { Field(prompt, { prompt = it }, L("Tell Her when it fires"), Modifier.padding(horizontal = 16.dp), id = "trigger-prompt") }
        if (bad != null) item { T(bad!!, Modifier.padding(horizontal = 20.dp), color = colors.orange) }
        item {
            ButtonRow(L("Save"), id = "trigger-save") {
                val secs = if (custom.isBlank()) interval else parseInterval(custom)
                if (name.isBlank() || prompt.isBlank() || script.isBlank() || secs == null) {
                    bad = L("Fill in the name, script and prompt. The interval must be at least 5 seconds.")
                    return@ButtonRow
                }
                scope.launch {
                    try {
                        val body = JSON.obj("bot_id" to bot.id, "name" to name.trim(), "prompt" to prompt, "script" to script, "interval_secs" to secs, "mode" to mode, "retries" to retries)
                        val r = if (triggerID == null) {
                            chat.call("bots/trigger_create", body)
                        } else {
                            chat.call("bots/trigger_update", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID, "name" to name.trim(), "prompt" to prompt, "script" to script, "interval_secs" to secs, "mode" to mode, "retries" to retries))
                        }
                        val id = r["trigger"]["summary"]["id"].string ?: return@launch
                        model.path = model.path.dropLast(1) + Route.Trigger(id)
                    } catch (e: Exception) {
                        bad = e.message
                    }
                }
            }
        }
    }
}

@Composable
fun TriggerRunPage(triggerID: String, runID: String) {
    TriggersPlace(L("Check Details"), "trigger-run") { chat, _, bot ->
        var outcome by remember { mutableStateOf<String?>(null) }
        var note by remember { mutableStateOf<String?>(null) }
        LaunchedEffect(runID) {
            val r = runCatching { chat.call("bots/trigger_run", JSON.obj("bot_id" to bot.id, "trigger_id" to triggerID, "run_id" to runID)) }.getOrNull()
            outcome = r?.get("run")?.get("outcome")?.string
            note = r?.get("run")?.get("note")?.string
        }
        Page(L("Check Details"), Modifier.testTag("trigger-run")) {
            item { LabeledRow(L("Result"), outcome ?: L("Running…")) }
            if (note != null) item { T(note!!, Modifier.padding(20.dp)) }
        }
    }
}

private fun intervalText(secs: Int): String = when {
    secs % 3600 == 0 -> "${secs / 3600}h"
    secs % 60 == 0 -> "${secs / 60}m"
    else -> "${secs}s"
}

private fun parseInterval(text: String): Int? {
    val raw = text.trim().lowercase()
    val n = raw.takeWhile { it.isDigit() }.toIntOrNull() ?: return null
    val unit = raw.dropWhile { it.isDigit() }.trim()
    val secs = when (unit) {
        "", "s", "sec", "secs", "second", "seconds" -> n
        "m", "min", "mins", "minute", "minutes" -> n * 60
        "h", "hr", "hrs", "hour", "hours" -> n * 3600
        else -> return null
    }
    return secs.takeIf { it in 5..86_400 }
}

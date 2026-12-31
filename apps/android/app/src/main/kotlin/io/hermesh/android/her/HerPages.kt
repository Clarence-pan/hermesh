package io.hermesh.android.her

import android.annotation.SuppressLint
import android.graphics.Bitmap
import android.os.Message
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebStorage
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import hermesh.local.v1.Local
import io.hermesh.android.Authentication
import io.hermesh.android.Expectation
import io.hermesh.android.LocalModel
import io.hermesh.android.Route
import io.hermesh.android.links.byteText
import io.hermesh.android.session.SearchField
import io.hermesh.android.signingTimeout
import io.hermesh.android.ui.ActivityIndicator
import io.hermesh.android.ui.Alert
import io.hermesh.android.ui.AlertButton
import io.hermesh.android.ui.BadgeSize
import io.hermesh.android.ui.BarTextButton
import io.hermesh.android.ui.ButtonLook
import io.hermesh.android.ui.ButtonRow
import io.hermesh.android.ui.CheckRow
import io.hermesh.android.ui.ConfirmAnchor
import io.hermesh.android.ui.EnvironmentBadge
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.LabeledRow
import io.hermesh.android.ui.ListRow
import io.hermesh.android.ui.NavRow
import io.hermesh.android.ui.Page
import io.hermesh.android.ui.PickerRow
import io.hermesh.android.ui.PresentedSheet
import io.hermesh.android.ui.Rounded
import io.hermesh.android.ui.SheetHeight
import io.hermesh.android.ui.SmallButton
import io.hermesh.android.ui.Switch
import io.hermesh.android.ui.Sym
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.Unavailable
import io.hermesh.android.ui.bold
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.confirmAnchor
import io.hermesh.android.ui.copyText
import io.hermesh.android.ui.environmentState
import io.hermesh.android.ui.listEnd
import io.hermesh.android.ui.logoID
import io.hermesh.android.ui.monospaced
import io.hermesh.android.ui.section
import io.hermesh.android.ui.semibold
import io.hermesh.android.ui.size
import io.hermesh.her.HerBot
import io.hermesh.her.HerChatGPT
import io.hermesh.her.HerMachine
import io.hermesh.her.HerModel
import io.hermesh.her.HerModelTrouble
import io.hermesh.her.HerModels
import io.hermesh.her.HerOpenCode
import io.hermesh.her.HerProviderRow
import io.hermesh.her.HerProviders
import io.hermesh.her.HerSignInEnd
import io.hermesh.her.HerStorage
import io.hermesh.her.JSON
import io.hermesh.her.herAnswers
import io.hermesh.her.herEnvironments
import io.hermesh.her.herKeyPage
import io.hermesh.her.herModelName
import io.hermesh.her.herReachable
import io.hermesh.kit.Formats
import io.hermesh.kit.L
import io.hermesh.kit.SigningPreview
import io.hermesh.kit.Strings
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.net.URI
import java.time.Duration
import java.time.Instant

// The pages under Her's Settings tab (docs/her-panel-demo.html): her model with the environment's model sign-ins and
// providers (what the console's Models page manages), a provider's models, and her environment: where she runs, the
// storage of her data there, its console, and turning her off there. As iOS's HerPages.swift.

// Shared pieces

/** A provider's name in the app's language. */
fun herProviderTitle(p: HerProviderRow): String = herPlanTitle(p.id)?.first ?: p.name(Strings.language.substringBefore('-'))

private val herProviderLogos = mapOf(
    "deepseek" to "deepseek", "anthropic" to "claude", "google" to "gemini", "gemini" to "gemini", "xai" to "grok", "moonshot" to "kimi",
    "moonshotai" to "kimi", "kimi" to "kimi", "qwen" to "qwen", "alibaba" to "qwen", "bailian-token-plan" to "qwen", "opencode-go" to "opencode",
)

/** A provider's mark: its logo where the app has one, else its first letters. */
@Composable
fun HerProviderTile(id: String, name: String, size: Dp = 34.dp) {
    val shape = Rounded(size * 0.26f)
    val logo = herProviderLogos[id]?.let { logoID(it) }?.takeIf { it != 0 }
    Box(
        Modifier.size(size).clip(shape).background(if (logo != null) Color.White else colors.fill2).border(0.5.dp, colors.label.copy(alpha = 0.1f), shape).clearAndSetSemantics {},
        contentAlignment = Alignment.Center,
    ) {
        if (logo != null) {
            Image(painterResource(logo), null, Modifier.padding(size * 0.16f).fillMaxSize(), contentScale = ContentScale.Fit)
        } else {
            T(name.take(1).uppercase(), style = Type.body.size((size.value * 0.42f).sp).bold, color = colors.secondaryLabel)
        }
    }
}

/** Bytes as people read them: "1.8 GB". */
fun herBytes(n: Long): String = byteText(n)

/** A moment as a named relative time ("2 hours ago", "yesterday"), as iOS's .relative(presentation: .named). */
fun herRelative(d: Instant, now: Instant): String {
    val f = android.icu.text.RelativeDateTimeFormatter.getInstance(Formats.locale)
    val s = Duration.between(d, now).seconds
    val ago = s >= 0
    val a = kotlin.math.abs(s)
    val dir = if (ago) android.icu.text.RelativeDateTimeFormatter.Direction.LAST else android.icu.text.RelativeDateTimeFormatter.Direction.NEXT
    fun rel(n: Long, unit: android.icu.text.RelativeDateTimeFormatter.RelativeUnit) = f.format(n.toDouble(), dir, unit)
    return when {
        a < 60 -> f.format(android.icu.text.RelativeDateTimeFormatter.Direction.PLAIN, android.icu.text.RelativeDateTimeFormatter.AbsoluteUnit.NOW)
        a < 3600 -> rel(a / 60, android.icu.text.RelativeDateTimeFormatter.RelativeUnit.MINUTES)
        a < 86400 -> rel(a / 3600, android.icu.text.RelativeDateTimeFormatter.RelativeUnit.HOURS)
        a < 2 * 86400 -> f.format(dir, android.icu.text.RelativeDateTimeFormatter.AbsoluteUnit.DAY)
        a < 7 * 86400 -> rel(a / 86400, android.icu.text.RelativeDateTimeFormatter.RelativeUnit.DAYS)
        a < 30 * 86400 -> rel(a / (7 * 86400), android.icu.text.RelativeDateTimeFormatter.RelativeUnit.WEEKS)
        a < 365 * 86400 -> rel(a / (30 * 86400), android.icu.text.RelativeDateTimeFormatter.RelativeUnit.MONTHS)
        else -> rel(a / (365 * 86400), android.icu.text.RelativeDateTimeFormatter.RelativeUnit.YEARS)
    }
}

/** What a provider's row says: where its key comes from, how many of its models the menu shows, when its list was read. */
fun herProviderLine(p: HerProviderRow, models: HerModels, now: Instant): String {
    val source: String? = p.customHost ?: when (p.credential) {
        "stored" -> L("Credential store")
        "env" -> p.credentialSource?.let { L("Environment variable %@", it) }
        "config" -> "models.toml"
        "command" -> L("From a command")
        else -> null
    }
    val all = models.models.filter { it.provider == p.id }
    val shown = L("%lld of %lld models shown", (p.shown ?: all.count { it.shown }).toLong(), (p.models ?: all.size).toLong())
    val updated: String? = if (p.refreshing) L("Refreshing…") else p.fetchedAt?.let { L("Updated %@", herRelative(it, now)) }
    return listOfNotNull(source, shown, updated).joinToString(" · ")
}

/** Sets Her's model, saying so when the thinking level it had is not one the new model offers. */
private fun herChooseModel(chat: HerChat, model: io.hermesh.android.AppModel, m: String) {
    val s = chat.live ?: return
    // Her keeps the level when the new model offers it, else takes the one it starts with: said when it changes.
    val after = chat.models.thinking(m, s.thinking)
    if (m != s.model && s.thinking != "default" && after != s.thinking) {
        model.show(L("%@ has no “%@” level; thinking is now “%@”", chat.models.title(m), herThinkingName(s.thinking), herThinkingName(after)))
    }
    model.scope.launch { chat.op(JSON.obj("type" to JSON.Str("set_model"), "model" to JSON.Str(m))) }
}

/**
 * Sets the model the assistant's sub-agents run on (`m` null: what the conversation that starts them does), and how
 * hard they think; without a level her keeps the one they have when the model offers it.
 */
private fun herSetSubAgents(chat: HerChat, model: io.hermesh.android.AppModel, bot: HerBot, m: String?, thinking: String? = null) {
    val params = buildMap {
        put("bot_id", JSON.Str(bot.id))
        if (m != null) put("model", JSON.Str(m))
        if (thinking != null) put("thinking", JSON.Str(thinking))
    }
    model.scope.launch {
        try {
            chat.callAlone("bots/set_sub_agent", JSON.Obj(params))
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            model.show(e.message ?: "")
        }
    }
}

// Model

/** Whose model a choice is: the main conversation's, or that of the sub-agents the assistant starts. */
enum class HerModelTarget { MAIN, SUB_AGENTS }

/**
 * Her's model and how hard she thinks, then where the environment's models come from: a ChatGPT subscription, Token
 * Plans and providers' keys (the console's Models page). Each provider opens a page of its own.
 */
@Composable
fun HerModelPage() {
    HerEnvironmentPage { chat, machine -> androidx.compose.runtime.key(chat) { HerModelList(chat, machine) } }
}

/** The model menu, as a page of its own (a Picker with the navigationLink style). */
@Composable
fun HerModelChoicePage(target: HerModelTarget) {
    HerEnvironmentPage { chat, _ ->
        val model = LocalModel.current
        val s = chat.live
        val bot = chat.bot

        @Composable
        fun Menu(current: String?, choose: (String) -> Unit) {
            for (m in chat.models.menu(current)) {
                CheckRow(chat.models.provider(m.provider)?.let { "${m.name} · ${it.name}" } ?: m.name, m.id == current, id = "her-model-${m.id}") {
                    choose(m.id)
                    model.pop()
                }
            }
        }
        Page(if (target == HerModelTarget.MAIN) L("Model") else L("Sub-agent Model"), Modifier.testTag("her-model-choices")) {
            when (target) {
                HerModelTarget.MAIN -> if (s != null) section("models") { Menu(s.model) { herChooseModel(chat, model, it) } }
                HerModelTarget.SUB_AGENTS -> if (bot != null) {
                    val current = bot.subAgent?.model
                    section("follow") {
                        CheckRow(L("Same as Main Conversation"), current == null, id = "her-sub-agent-follow") {
                            if (current != null) herSetSubAgents(chat, model, bot, null)
                            model.pop()
                        }
                    }
                    section("models") { Menu(current) { if (it != current) herSetSubAgents(chat, model, bot, it) } }
                }
            }
            listEnd()
        }
    }
}

private data class FbDraft(val key: Int, val model: String, val thinking: String)

/** 和主模型或其他降级项同一服务商时只提示。斜杠前是服务商。 */
private fun sharesProvider(model: String, others: List<String>): Boolean {
    val provider = model.substringBefore('/').trim()
    if (provider.isEmpty() || model.isBlank()) return false
    return others.any { it.isNotBlank() && it.substringBefore('/').trim() == provider }
}

/** 新的降级项优先选一个还没出现、而且服务商不同的模型。 */
private fun nextFallback(primary: String, existing: List<String>, menu: List<HerModel>): String? {
    val used = (listOf(primary) + existing).filter { it.isNotEmpty() }.toSet()
    val provider = primary.substringBefore('/')
    val free = menu.filter { it.id !in used }
    return (free.firstOrNull { it.provider != provider } ?: free.firstOrNull())?.id ?: menu.firstOrNull { it.id == primary }?.id
}

/** What to know about the sub-agents' model: what is wrong with the one chosen, and what the choice covers. */
@Composable
private fun HerSubAgentNotes(trouble: HerModelTrouble?) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        when (trouble) {
            HerModelTrouble.UNAVAILABLE -> T(L("This model isn’t available right now. Sub-agents use the main conversation’s model for the time being."), color = colors.orange)
            HerModelTrouble.NO_IMAGES -> T(L("This model doesn’t support images, so sub-agents can’t view screenshots or document pages."))
            null -> Unit
        }
        T(L("Applies to sub-agents started from now on. Coding agents and scheduled tasks are not affected."))
    }
}

@Composable
private fun HerModelList(chat: HerChat, machine: HerMachine) {
    val buildRaw = herBuildRaw(machine)
    LaunchedEffect(buildRaw) { rememberHerBuild(machine) }
    val model = LocalModel.current
    val p = colors
    val scope = rememberCoroutineScope()
    val uriHandler = LocalUriHandler.current
    var gpt by remember { mutableStateOf<HerChatGPT?>(null) }
    var opencode by remember { mutableStateOf<HerOpenCode?>(null) }
    var providers by remember { mutableStateOf<HerProviders?>(null) }
    var models by remember { mutableStateOf(HerModels.none) }
    var failed by remember { mutableStateOf<String?>(null) }
    var signingIn by remember { mutableStateOf<Job?>(null) }
    var ocPolling by remember { mutableStateOf<Job?>(null) }
    var forgetting by remember { mutableStateOf(false) }
    var forgettingOc by remember { mutableStateOf(false) }
    val forgetFrom = remember { ConfirmAnchor() }
    val forgetOcFrom = remember { ConfirmAnchor() }
    var enablingThinking by remember { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf<HerKeyKind?>(null) }
    var addingShown by remember { mutableStateOf<HerKeyKind?>(null) }
    var reorderFallbacks by remember { mutableStateOf(false) }
    val livePolicy = chat.live
    val policyKey = livePolicy?.let { s ->
        s.fallbacks.joinToString("|") { "${it.model}\u0001${it.thinking}" } + "|${s.failoverThreshold}|${s.failoverCooldownSecs}"
    } ?: ""
    var drafts by remember(policyKey) {
        mutableStateOf(livePolicy?.fallbacks.orEmpty().mapIndexed { i, fallback -> FbDraft(policyKey.hashCode() + i, fallback.model, fallback.thinking) })
    }
    if (adding != null) addingShown = adding
    val reachable = herReachable(machine)

    suspend fun load() {
        if (!herReachable(machine)) return
        try {
            val (pr, m) = chat.abilities.providers()
            providers = pr
            models = m
            gpt = if (herAnswers(machine.her, "chatgpt/status") == false) null else runCatching { chat.abilities.chatGPT() }.getOrNull()
            opencode = if (herAnswers(machine.her, "opencode/status") == false) null else runCatching { chat.abilities.openCode() }.getOrNull()
            failed = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed = e.message ?: ""
        }
    }
    LaunchedEffect(reachable, chat.settingsChanged) { load() }
    DisposableEffect(Unit) { onDispose { signingIn?.cancel(); ocPolling?.cancel() } }

    fun signInOpenCode() {
        ocPolling?.cancel()
        ocPolling = scope.launch {
            try {
                val started = chat.abilities.openCodeLogin()
                opencode = started
                started.authorizeUrl?.let { runCatching { uriHandler.openUri(it) } }
                while (true) {
                    delay(2_000)
                    val next = chat.abilities.openCode()
                    opencode = next
                    if (!next.pending) {
                        if (next.ready) {
                            model.show(L("Signed in to OpenCode Go"))
                        } else if (next.state == "failed" && !next.message.isNullOrEmpty()) {
                            model.show(next.message!!)
                        }
                        break
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                model.show(e.message ?: "")
            } finally {
                ocPolling = null
            }
            load()
        }
    }

    fun cancelOpenCode() {
        ocPolling?.cancel()
        ocPolling = null
        val id = opencode?.loginId ?: return
        scope.launch {
            opencode = runCatching { chat.abilities.openCodeCancel(id) }.getOrNull()
            load()
        }
    }

    fun signIn() {
        signingIn = scope.launch {
            try {
                when (val end = chat.signInChatGPTAlone()) {
                    is HerSignInEnd.Connected -> model.show(L("Signed in to ChatGPT"))
                    is HerSignInEnd.Cancelled -> Unit
                    is HerSignInEnd.Failed -> model.show(end.why.ifEmpty { L("Couldn’t sign in to ChatGPT") })
                }
            } finally {
                signingIn = null
            }
            load()
        }
    }

    Page(L("Model"), Modifier.testTag("her-model-page")) {
        val s = chat.live
        if (s != null) {
            section("model", L("Main Conversation")) {
                NavRow(L("Model"), value = chat.models.title(s.model), id = "her-model") { model.push(Route.HerModelChoice(HerModelTarget.MAIN)) }
                val levels = chat.models.thinkingLevels(s.model)
                if (levels.isNotEmpty()) {
                    PickerRow(L("Thinking"), (listOf("default") + levels).map { it to herThinkingName(it) }, s.thinking, id = "her-thinking") { l ->
                        if (l == s.thinking) return@PickerRow
                        if (s.thinking == "off" && l != "off") {
                            enablingThinking = l
                        } else {
                            scope.launch { chat.op(JSON.obj("type" to JSON.Str("set_model"), "model" to JSON.Str(s.model), "thinking" to JSON.Str(l))) }
                        }
                    }
                }
            }
            val threshold = s.failoverThreshold.coerceIn(1, 20)
            val minutes = (s.failoverCooldownSecs / 60).coerceIn(1, 10080)
            fun send(rows: List<FbDraft>, nextThreshold: Int = threshold, nextMinutes: Int = minutes) {
                rememberHerBuild(machine)
                scope.launch {
                    chat.op(JSON.obj(
                        "type" to "set_fallbacks",
                        "models" to rows.map { mapOf("model" to it.model, "thinking" to it.thinking) },
                        "threshold" to nextThreshold.coerceIn(1, 20),
                        "cooldown_secs" to nextMinutes.coerceIn(1, 10080) * 60,
                    ))
                }
            }
            section(
                "fallbacks",
                L("Fallback models"),
                L("Tried in this order after the primary. A different provider is more likely to be up when the primary is not."),
                headerTrailing = {
                    SmallButton(if (reorderFallbacks) L("Done") else L("Reorder"), id = "her-fallback-reorder") { reorderFallbacks = !reorderFallbacks }
                },
            ) {
                val active = s.activeModel
                if (active != null) {
                    ListRow { T(L("Now answering with %@", chat.models.title(active)), style = Type.footnote, color = p.orange) }
                }
                PickerRow(L("Failures before switching"), (1..20).map { it to it.toString() }, threshold, id = "her-failover-threshold") { n ->
                    send(drafts, nextThreshold = n)
                }
                val minuteChoices = (listOf(15, 30, 60, 180, 360, 720, 1440, 10080) + minutes).distinct().sorted()
                PickerRow(L("Cooldown (minutes)"), minuteChoices.map { it to it.toString() }, minutes, id = "her-failover-cooldown") { n ->
                    send(drafts, nextMinutes = n)
                }
                Reorderable(drafts, reorderFallbacks, true, { "${it.key}" }, { order ->
                    val next = order.mapNotNull { id -> drafts.firstOrNull { it.key.toString() == id } }
                    drafts = next
                    send(next)
                }) { row, handle ->
                    val index = drafts.indexOfFirst { it.key == row.key }
                    val others = listOf(s.model) + drafts.filter { it.key != row.key }.map { it.model }
                    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            T(L("Fallback %lld", index + 1), Modifier.weight(1f), style = Type.footnote.semibold, color = p.secondaryLabel)
                            if (reorderFallbacks) {
                                Box(handle.size(44.dp).semantics { contentDescription = L("Reorder") }, contentAlignment = Alignment.Center) {
                                    Sym("line.3.horizontal", 20.dp, color = p.tertiaryLabel)
                                }
                            } else {
                                SmallButton(L("Remove"), id = "her-fallback-remove-$index") {
                                    val next = drafts.filter { it.key != row.key }
                                    drafts = next
                                    send(next)
                                }
                            }
                        }
                        val choices = chat.models.menu(row.model).map { m ->
                            val label = chat.models.provider(m.provider)?.let { "${m.name} · ${it.name}" } ?: m.name
                            m.id to label
                        }
                        PickerRow(L("Model"), choices, row.model) { id ->
                            val thinking = chat.models.thinking(id, row.thinking)
                            val next = drafts.map { if (it.key == row.key) it.copy(model = id, thinking = thinking) else it }
                            drafts = next
                            send(next)
                        }
                        val levels = chat.models.thinkingLevels(row.model)
                        if (levels.isNotEmpty()) {
                            PickerRow(L("Thinking"), (listOf("default") + levels).map { it to herThinkingName(it) }, row.thinking) { level ->
                                val next = drafts.map { if (it.key == row.key) it.copy(thinking = level) else it }
                                drafts = next
                                send(next)
                            }
                        }
                        if (sharesProvider(row.model, others)) {
                            T(L("Same provider as another model. A different provider is more likely to help."), style = Type.footnote, color = p.orange)
                        }
                    }
                }
                ButtonRow(if (drafts.size >= 8) L("Eight fallbacks is the limit") else L("Add a fallback"), id = "her-fallback-add", enabled = drafts.size < 8 && nextFallback(s.model, drafts.map { it.model }, chat.models.menu(null)) != null) {
                    val id = nextFallback(s.model, drafts.map { it.model }, chat.models.menu(null)) ?: return@ButtonRow
                    val next = drafts + FbDraft((drafts.maxOfOrNull { it.key } ?: 0) + 1, id, "default")
                    drafts = next
                    send(next)
                }
            }
            val calls = s.codeMaxCalls.coerceIn(1, 1000)
            val chosen = s.codeModels
            fun sendCode(enabled: Boolean = s.codeEnabled, maxCalls: Int = calls, models: List<String> = chosen) {
                scope.launch {
                    chat.op(JSON.obj(
                        "type" to "set_code_mode",
                        "enabled" to JSON.Bool(enabled),
                        "max_calls" to maxCalls.coerceIn(1, 1000),
                        "models" to models,
                    ))
                }
            }
            section(
                "code",
                L("Code mode"),
                L("A script can call tools. The chat shows one run_code row; each call inside it is on the log tab. Nothing is checked until you choose a model."),
            ) {
                ListRow(onClick = { sendCode(enabled = !s.codeEnabled) }, id = "her-code-enabled") {
                    T(L("Let a script call tools"), Modifier.weight(1f), style = Type.body)
                    Switch(s.codeEnabled)
                }
                val presets = (listOf(1, 5, 10, 20, 50, 100, 200, 500, 1000) + calls).distinct().sorted()
                PickerRow(L("Max tool calls"), presets.map { it to it.toString() }, calls, id = "her-code-max-calls") { n ->
                    sendCode(maxCalls = n)
                }
                if (calls > 100) {
                    ListRow { T(L("More than 100 calls in one script is hard to review. The hard limit is 1000."), style = Type.footnote, color = p.orange) }
                }
                ListRow {
                    T(L("Each run times out at %llds by default, and at most %llds, the same as bash.", s.codeTimeoutSecs, s.codeTimeoutMaxSecs), style = Type.footnote, color = p.secondaryLabel)
                }
                val menu = chat.models.menu(s.model)
                val extra = chosen.filter { id -> menu.none { it.id == id } }
                for (m in menu) {
                    val on = m.id in chosen
                    ListRow(onClick = { sendCode(models = if (on) chosen.filter { it != m.id } else chosen + m.id) }, id = "her-code-model-${m.id}") {
                        Column(Modifier.weight(1f)) {
                            T(m.name, style = Type.body)
                            T(m.id, style = Type.footnote.monospaced, color = p.secondaryLabel)
                        }
                        Switch(on)
                    }
                }
                for (id in extra) {
                    val on = id in chosen
                    ListRow(onClick = { sendCode(models = if (on) chosen.filter { it != id } else chosen + id) }, id = "her-code-model-$id") {
                        T(chat.models.title(id), Modifier.weight(1f), style = Type.body)
                        Switch(on)
                    }
                }
            }
        }
        val bot = chat.bot
        if (bot != null) {
            val chosen = bot.subAgent
            section("sub-agents", L("Sub-agents"), footerContent = { HerSubAgentNotes(chosen?.let { chat.models.trouble(it.model) }) }) {
                if (herAnswers(machine.her, "bots/set_sub_agent") == false) {
                    ListRow(id = "her-sub-agent-model") {
                        T(L("Model"), Modifier.weight(1f), style = Type.body)
                        T(L("Needs Update"), style = Type.body, color = p.secondaryLabel)
                    }
                } else {
                    NavRow(L("Model"), value = chosen?.let { chat.models.title(it.model) } ?: L("Same as Main Conversation"), id = "her-sub-agent-model") {
                        model.push(Route.HerModelChoice(HerModelTarget.SUB_AGENTS))
                    }
                    val levels = chosen?.let { chat.models.thinkingLevels(it.model) }.orEmpty()
                    if (chosen != null && levels.isNotEmpty()) {
                        PickerRow(L("Thinking"), (listOf("default") + levels).map { it to herThinkingName(it) }, chosen.thinking, id = "her-sub-agent-thinking") { l ->
                            if (l != chosen.thinking) herSetSubAgents(chat, model, bot, chosen.model, l)
                        }
                    }
                }
            }
        }
        val pr = providers
        val f = failed
        when {
            herAnswers(machine.her, "chatgpt/status") == false -> section("update") { ListRow { T(io.hermesh.kit.APIError.needsUpdateText, style = Type.body, color = p.secondaryLabel) } }
            pr != null -> {
                section("chatgpt", L("Use a Subscription"), L("Uses the account’s subscription; API keys are billed separately.")) {
                    ChatGPTRow(gpt, models, signingIn != null, reachable, { signingIn?.cancel() }, forgetFrom, { forgetting = true }, ::signIn)
                    if (herAnswers(machine.her, "opencode/status") != false) {
                        OpenCodeRow(opencode, models, reachable, ::cancelOpenCode, forgetOcFrom, { forgettingOc = true }, ::signInOpenCode)
                    }
                }
                if (pr.plans.isNotEmpty()) {
                    section("plans", L("Token Plan")) {
                        for (row in pr.addedPlans) ProviderRow(row, models)
                        if (pr.plansLeft.isNotEmpty()) {
                            ListRow(onClick = { adding = HerKeyKind.PLAN }, id = "her-plan-add") {
                                Box(Modifier.size(34.dp).background(p.fill2, Rounded(9.dp)), contentAlignment = Alignment.Center) { Sym("plus", 17.dp, color = p.accent) }
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    T(L("Connect a Token Plan"), style = Type.body, color = p.accent)
                                    T(L("Connect a model plan you already have"), style = Type.footnote, color = p.secondaryLabel)
                                }
                            }
                        }
                    }
                }
                section("keys", L("API and Custom Services")) {
                    for (row in pr.keyed) ProviderRow(row, models)
                    ButtonRow(L("Add an API Service"), id = "her-provider-add", enabled = pr.keyChoices.isNotEmpty()) { adding = HerKeyKind.KEY }
                }
            }
            f != null -> section("failed") { ListRow { T(f, style = Type.body, color = p.secondaryLabel) } }
            else -> section("loading") { ListRow { Box(Modifier.weight(1f), contentAlignment = Alignment.Center) { ActivityIndicator() } } }
        }
        listEnd()
    }
    enablingThinking?.let { level ->
        Alert(
            L("Turn on thinking?"), L("For better results and faster responses, turning on thinking isn’t recommended."), { enablingThinking = null },
            buttons = listOf(
                AlertButton(L("Cancel"), AlertButton.Role.CANCEL),
                AlertButton(L("Turn On Anyway")) {
                    val s = chat.live
                    if (s != null) scope.launch { chat.op(JSON.obj("type" to JSON.Str("set_model"), "model" to JSON.Str(s.model), "thinking" to JSON.Str(level))) }
                },
            ),
        )
    }
    if (forgetting) {
        Alert(
            L("Forget the ChatGPT account?"), L("Her stops using the subscription on %@, and its sign-in is deleted there.", machine.machineName), { forgetting = false },
            buttons = listOf(
                AlertButton(L("Cancel"), AlertButton.Role.CANCEL),
                AlertButton(L("Forget Account"), AlertButton.Role.DESTRUCTIVE) {
                    scope.launch {
                        try { gpt = chat.abilities.forgetChatGPT() } catch (e: CancellationException) { throw e } catch (e: Exception) { model.show(e.message ?: "") }
                        load()
                    }
                },
            ),
            from = forgetFrom,
        )
    }
    if (forgettingOc) {
        Alert(
            L("Disconnect OpenCode Go?"), L("Her stops using the OpenCode Go subscription on %@, and its sign-in is deleted there.", machine.machineName), { forgettingOc = false },
            buttons = listOf(
                AlertButton(L("Cancel"), AlertButton.Role.CANCEL),
                AlertButton(L("Disconnect"), AlertButton.Role.DESTRUCTIVE) {
                    scope.launch {
                        try { opencode = chat.abilities.openCodeLogout() } catch (e: CancellationException) { throw e } catch (e: Exception) { model.show(e.message ?: "") }
                        load()
                    }
                },
            ),
            from = forgetOcFrom,
        )
    }
    addingShown?.let { kind ->
        HerKeySheet(chat, machine, kind, if (kind == HerKeyKind.PLAN) providers?.plansLeft ?: emptyList() else providers?.keyChoices ?: emptyList(), adding != null, close = { adding = null }) {
            scope.launch { load() }
        }
    }
}

@Composable
private fun ChatGPTRow(
    gpt: HerChatGPT?,
    models: HerModels,
    signingIn: Boolean,
    reachable: Boolean,
    cancel: () -> Unit,
    forgetFrom: ConfirmAnchor,
    forget: () -> Unit,
    signIn: () -> Unit,
) {
    val p = colors
    val provider = gpt?.provider
    ListRow {
        HerProviderTile("openai", "ChatGPT")
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T("ChatGPT", style = Type.body)
            when {
                signingIn || gpt?.pending == true -> T(L("Waiting for the sign-in in the browser…"), style = Type.footnote, color = p.secondaryLabel)
                gpt?.ready == true && provider != null -> T(
                    L("Connected · %lld of %lld models shown", models.models.count { it.provider == provider && it.shown }.toLong(), models.models.count { it.provider == provider }.toLong()),
                    style = Type.footnote, color = p.secondaryLabel,
                )
                gpt?.expired == true -> T(L("The sign-in expired; sign in again"), style = Type.footnote, color = p.orange)
                else -> T(L("Sign in with a ChatGPT account"), style = Type.footnote, color = p.secondaryLabel)
            }
        }
        when {
            signingIn -> SmallButton(L("Cancel")) { cancel() }
            gpt?.ready == true -> SmallButton(L("Forget Account"), Modifier.confirmAnchor(forgetFrom), id = "her-chatgpt-forget") { forget() }
            else -> SmallButton(L("Sign In"), look = ButtonLook.PROMINENT, enabled = reachable, id = "her-chatgpt-sign-in") { signIn() }
        }
    }
}

@Composable
private fun OpenCodeRow(
    oc: HerOpenCode?,
    models: HerModels,
    reachable: Boolean,
    cancel: () -> Unit,
    forgetFrom: ConfirmAnchor,
    forget: () -> Unit,
    signIn: () -> Unit,
) {
    val p = colors
    val provider = oc?.provider
    ListRow {
        HerProviderTile("opencode-go", "OpenCode Go")
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T("OpenCode Go", style = Type.body)
            when {
                oc?.pending == true -> {
                    val text = oc.userCode?.let { L("Confirm code %@ in the browser…", it) } ?: L("Waiting for the sign-in in the browser…")
                    T(text, style = Type.footnote, color = p.secondaryLabel)
                }
                oc?.ready == true && provider != null -> T(
                    L("Connected · %lld of %lld models shown", models.models.count { it.provider == provider && it.shown }.toLong(), models.models.count { it.provider == provider }.toLong()),
                    style = Type.footnote, color = p.secondaryLabel,
                )
                oc?.expired == true -> T(L("The sign-in expired; sign in again"), style = Type.footnote, color = p.orange)
                else -> T(L("Sign in with an OpenCode account (Go)"), style = Type.footnote, color = p.secondaryLabel)
            }
        }
        when {
            oc?.pending == true -> SmallButton(L("Cancel")) { cancel() }
            oc?.ready == true -> SmallButton(L("Disconnect"), Modifier.confirmAnchor(forgetFrom), id = "her-opencode-disconnect") { forget() }
            else -> SmallButton(L("Sign In"), look = ButtonLook.PROMINENT, enabled = reachable, id = "her-opencode-sign-in") { signIn() }
        }
    }
}

@Composable
private fun ProviderRow(row: HerProviderRow, models: HerModels) {
    val model = LocalModel.current
    val p = colors
    val title = herProviderTitle(row)
    NavRow(
        title, id = "her-provider-${row.id}", leading = { HerProviderTile(row.id, title) },
        titleContent = {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                T(title, style = Type.body)
                T(herProviderLine(row, models, model.now), style = Type.footnote, color = p.secondaryLabel, maxLines = 2)
                row.listingError?.let { T(L("The last refresh failed: %@", it), style = Type.footnote, color = p.orange, maxLines = 2) }
            }
        },
    ) { model.push(Route.HerProvider(row.id)) }
}

// A provider

/** A provider's models, each in the model menu or not; refreshing its list, replacing its key and removing it. */
@Composable
fun HerProviderPage(id: String) {
    HerEnvironmentPage { chat, machine -> androidx.compose.runtime.key(chat) { HerProviderList(chat, machine, id) } }
}

@Composable
private fun HerProviderList(chat: HerChat, machine: HerMachine, id: String) {
    val model = LocalModel.current
    val p = colors
    val scope = rememberCoroutineScope()
    var provider by remember { mutableStateOf<HerProviderRow?>(null) }
    var models by remember { mutableStateOf(HerModels.none) }
    var query by remember { mutableStateOf("") }
    var removing by remember { mutableStateOf(false) }
    val removeFrom = remember { ConfirmAnchor() }
    var replacing by remember { mutableStateOf(false) }
    var replacingMounted by remember { mutableStateOf(false) }
    if (replacing) replacingMounted = true
    var refreshing by remember { mutableStateOf(false) }
    // Switches turned here, shown at once until the list says so too.
    var showing by remember { mutableStateOf<Map<String, Boolean>>(emptyMap()) }
    val reachable = herReachable(machine)

    suspend fun load() {
        if (!herReachable(machine)) return
        val (pr, m) = try { chat.abilities.providers() } catch (e: CancellationException) { throw e } catch (_: Exception) { return }
        provider = pr.all.firstOrNull { it.id == id }
        models = m
        showing = showing.filter { (k, v) -> m.models.firstOrNull { it.id == k }?.shown != v }
    }
    LaunchedEffect(reachable, chat.settingsChanged) { load() }

    fun show(m: HerModel, on: Boolean) {
        showing = showing + (m.id to on)
        scope.launch {
            try {
                chat.abilities.showModel(m.id, on)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                showing = showing - m.id
                model.show(e.message ?: "")
            }
            load()
        }
    }

    val mine = models.models.filter { it.provider == id }
    val found = if (query.isEmpty()) mine else mine.filter { it.name.contains(query, ignoreCase = true) || it.id.contains(query, ignoreCase = true) }
    val pv = provider
    Page(pv?.let(::herProviderTitle) ?: "", Modifier.testTag("her-provider-page")) {
        item(key = "search") { Box(Modifier.padding(top = 4.dp)) { SearchField(query, { query = it }, L("Search Models"), id = "her-provider-search") } }
        if (pv == null) {
            section("loading") { ListRow { Box(Modifier.weight(1f), contentAlignment = Alignment.Center) { ActivityIndicator() } } }
        } else {
            val foot = when (pv.credential) {
                "env" -> L("Set in her environment on %@; to remove it, delete %@", machine.machineName, pv.credentialSource ?: "")
                "config" -> L("Set in ~/.her/models.toml on %@; to remove it, edit that file", machine.machineName)
                else -> null
            }
            section("about", footer = foot) {
                LabeledRow(L("Models"), herProviderLine(pv, models, model.now))
                pv.listingError?.let { ListRow { T(L("The last refresh failed: %@", it), style = Type.body, color = p.orange) } }
            }
            section("models", footer = L("Those turned on show in the model menu.")) {
                for (m in found) {
                    val on = showing[m.id] ?: m.shown
                    ListRow(Modifier.semantics(mergeDescendants = true) {}, onClick = { show(m, !on) }, id = "her-model-shown-${m.id}") {
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            T(m.name, style = Type.body)
                            if (m.name != herModelName(m.id)) T(herModelName(m.id), style = Type.footnote.monospaced, color = p.secondaryLabel)
                        }
                        Switch(on)
                    }
                }
                if (found.isEmpty()) ListRow { T(L("No models match"), style = Type.body, color = p.secondaryLabel) }
            }
            section("actions") {
                if (!pv.plan || pv.dynamicModels) {
                    val busy = refreshing || pv.refreshing
                    ButtonRow(if (busy) L("Refreshing…") else L("Refresh the List"), enabled = !busy) {
                        refreshing = true
                        scope.launch {
                            try { chat.abilities.refreshModels(id) } catch (e: CancellationException) { throw e } catch (e: Exception) { model.show(e.message ?: "") }
                            refreshing = false
                            load()
                        }
                    }
                }
                if (pv.removable) {
                    if (pv.credential == "stored") ButtonRow(L("Replace Key…")) { replacing = true }
                    ButtonRow(L("Remove"), id = "her-provider-remove", destructive = true, modifier = Modifier.confirmAnchor(removeFrom)) { removing = true }
                }
            }
        }
        listEnd()
    }
    if (removing && pv != null) {
        Alert(
            L("Remove %@?", herProviderTitle(pv)),
            when {
                pv.plan -> L("The key saved in this environment is removed; your plan with the provider is not cancelled.")
                pv.customHost != null -> L("Its models leave the menu, and its saved key goes too.")
                else -> L("Its key is deleted from the credential store on %@, and its models leave the menu.", machine.machineName)
            },
            { removing = false },
            buttons = listOf(
                AlertButton(L("Cancel"), AlertButton.Role.CANCEL),
                AlertButton(L("Remove"), AlertButton.Role.DESTRUCTIVE) {
                    scope.launch {
                        try {
                            if (pv.customHost != null) chat.abilities.removeProvider(id) else chat.abilities.removeKey(id)
                            model.show(L("Removed %@", herProviderTitle(pv)))
                            model.pop()
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            model.show(e.message ?: "")
                        }
                    }
                },
            ),
            from = removeFrom,
        )
    }
    if (replacingMounted && pv != null) {
        HerKeySheet(chat, machine, if (pv.plan) HerKeyKind.PLAN else HerKeyKind.KEY, listOf(pv), replacing, replacing = true, close = { replacing = false }) {
            scope.launch { load() }
        }
    }
}

// A key

enum class HerKeyKind { KEY, PLAN }

/**
 * Connecting a provider with its key, or a Token Plan with its own: choose one, paste its key. her asks the provider
 * first, and a key it refuses is not saved. The key goes to her's credential store on the machine; nothing here keeps it.
 */
@Composable
fun HerKeySheet(
    chat: HerChat,
    machine: HerMachine,
    kind: HerKeyKind,
    choices: List<HerProviderRow>,
    shown: Boolean,
    replacing: Boolean = false,
    close: () -> Unit,
    done: () -> Unit,
) {
    var chosen by remember(shown) { mutableStateOf<HerProviderRow?>(null) }
    var key by remember(shown) { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember(shown) { mutableStateOf<String?>(null) }
    val model = LocalModel.current
    val p = colors
    val scope = rememberCoroutineScope()
    val uri = LocalUriHandler.current
    val one = chosen ?: choices.singleOrNull()

    fun save(pr: HerProviderRow) {
        val k = key.trim()
        if (k.isEmpty() || busy) return
        busy = true
        error = null
        scope.launch {
            try {
                val verified = chat.abilities.setKey(pr.id, k)
                model.show(
                    when {
                        !verified && pr.plan -> L("Saved. A plan’s key is checked on its first reply.")
                        !verified -> L("Saved, though the provider couldn’t confirm this key yet")
                        replacing -> L("Key replaced")
                        else -> L("Connected %@", herProviderTitle(pr))
                    },
                )
                done()
                close()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message ?: ""
            }
            busy = false
        }
    }

    PresentedSheet(shown, close, id = "her-key-sheet", height = SheetHeight.LARGE) {
        val title = if (replacing) L("Replace Key") else if (kind == HerKeyKind.PLAN) L("Connect a Token Plan") else L("Add an API Service")
        Box(Modifier.weight(1f)) {
            Page(
                title,
                leading = {
                    BarTextButton(L("Cancel"), id = "cancel", onClick = close)
                    if (chosen != null && choices.size > 1) {
                        BarTextButton(L("Back")) {
                            chosen = null
                            key = ""
                            error = null
                        }
                    }
                },
            ) {
                if (one == null) {
                    section("choices", footer = if (kind == HerKeyKind.PLAN) L("Choose the service you subscribe to; its API key comes next.") else null) {
                        for (c in choices) {
                            ListRow(onClick = { chosen = c }, id = "her-key-choice-${c.id}") {
                                HerProviderTile(c.id, herProviderTitle(c))
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    T(herProviderTitle(c), style = Type.body)
                                    T(herPlanTitle(c.id)?.second ?: L("API Key"), style = Type.footnote, color = p.secondaryLabel)
                                }
                                Sym("chevron.right", 14.dp, color = p.tertiaryLabel)
                            }
                        }
                    }
                } else {
                    section("head") {
                        ListRow {
                            HerProviderTile(one.id, herProviderTitle(one), size = 40.dp)
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                T(herProviderTitle(one), style = Type.headline)
                                T(herPlanTitle(one.id)?.second ?: L("Paste this provider’s API key"), style = Type.footnote, color = p.secondaryLabel)
                            }
                        }
                    }
                    section("key", footerContent = {
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            error?.let { T(it, color = p.red) }
                            val env = one.credentialSource
                            if (one.credential == "env" && env != null) T(L("A key was read from the environment variable %@; one saved here is used only when it is not set.", env))
                            T(L("Kept on %@, where only Her reads it.", machine.machineName))
                        }
                    }) {
                        ListRow {
                            Field(
                                key, { key = it }, if (one.plan) L("Paste this plan’s API key") else L("API Key"), Modifier.weight(1f),
                                style = Type.body, id = "her-key", corrections = false, secure = true, done = { save(one) },
                            )
                        }
                        val page = one.keyPage ?: herKeyPage(one.id)
                        if (page != null) {
                            ButtonRow(if (one.plan) L("Get a Key") else L("Get a key from %@", herProviderTitle(one))) { runCatching { uri.openUri(page.toString()) } }
                        }
                    }
                    section("save") {
                        ListRow(onClick = { save(one) }, id = "her-key-save", enabled = !busy && key.isNotBlank()) {
                            Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                                if (busy) ActivityIndicator() else T(L("Save"), style = Type.body, color = if (key.isNotBlank()) p.accent else p.tertiaryLabel)
                            }
                        }
                    }
                }
                listEnd()
            }
        }
    }
}

// Environment

/**
 * Where Her runs: her environments, with the one shown checked; another machine to run her on; the storage of her data
 * there and its console; and turning her off there, her data kept or erased (docs/her-server.md §5.6).
 */
@Composable
fun HerEnvironmentSettings() {
    HerEnvironmentPage { chat, machine -> androidx.compose.runtime.key(chat) { HerEnvironmentList(chat, machine) } }
}

/** Whether an environment is online, and what is unread there. */
fun herEnvironmentDetail(e: HerMachine): String {
    val reach = if (herReachable(e)) L("Online") else L("Offline")
    return if (e.her.unread > 0) L("%@ · %u unread", reach, e.her.unread) else reach
}

/**
 * An environment in a list of them: its name, whether it is online and what is unread there, checked while it shows;
 * a tap goes there.
 */
@Composable
fun HerEnvironmentRow(environment: HerMachine, current: Boolean, choose: () -> Unit) {
    val model = LocalModel.current
    val p = colors
    val st = model.environmentState(environment)
    ListRow(
        Modifier.semantics(mergeDescendants = true) {
            contentDescription = "${environment.machineName}, ${herEnvironmentDetail(environment)}"
            if (current) stateDescription = L("Selected")
        },
        onClick = choose, id = "her-env-${environment.machineName}",
    ) {
        EnvironmentBadge(environment, BadgeSize.MD, tiled = true, state = st)
        T(environment.machineName, Modifier.weight(1f), style = Type.body, color = if (st.isLit) p.label else p.secondaryLabel, maxLines = 1)
        if (environment.her.unread > 0) {
            Box(Modifier.heightIn(min = 18.dp).widthIn(min = 18.dp).background(p.accent, androidx.compose.foundation.shape.CircleShape).padding(horizontal = 6.dp), contentAlignment = Alignment.Center) {
                T("${environment.her.unread}", style = Type.caption2.semibold, color = Color.White)
            }
        }
        if (current) Sym("checkmark", 17.dp, color = p.accent)
    }
}

@Composable
private fun HerEnvironmentList(chat: HerChat, machine: HerMachine) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var adding by remember { mutableStateOf(false) }
    var addingMounted by remember { mutableStateOf(false) }
    if (adding) addingMounted = true
    var turningOff by remember { mutableStateOf(false) }
    var total by remember { mutableStateOf<Long?>(null) }
    val reachable = herReachable(machine)
    val envs = herEnvironments(model.machines)
    LaunchedEffect(reachable) {
        if (reachable && herAnswers(machine.her, "storage/usage") != false) total = runCatching { chat.abilities.storage() }.getOrNull()?.total
    }

    /** Turns Her off on her machine (SetHer), erasing her data there if chosen. The dialog said which, so verification asks at once; the pages go, the environment with them. */
    fun turnOff(erase: Boolean) {
        val api = model.api ?: return
        model.signer.expect(Expectation.Types(setOf(SigningPreview.ADMIN_COMMAND)))
        val r = Local.SetHerRequest.newBuilder().setMachineId(machine.machineId).setEnabled(false).setErase(erase).build()
        scope.launch {
            try {
                api.call("SetHer", r, Local.SetHerResponse.parser(), signingTimeout)
                model.show(if (erase) L("Her is off on %@, and her data is erased", machine.machineName) else L("Her is off on %@", machine.machineName))
                // From the path, not a pop: the page may be empty by now, its environment gone.
                val gone = setOf(Route.HerSettings, Route.HerEnvironment, Route.HerStorage, Route.HerConsole)
                model.path = model.path.filterNot { it in gone }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                model.report(e)
            }
        }
    }

    Page(L("Environment"), Modifier.testTag("her-environment-page")) {
        section("runs-on", L("Runs On")) {
            for (e in envs) HerEnvironmentRow(e, e.machineId == machine.machineId) { model.her.machine = e.machineId }
            ButtonRow(L("Turn On Her on Another Machine…"), id = "her-env-add") { adding = true }
        }
        section("data", footer = L("The console is the web page that manages %@: models, connectors, skills, web search, the browser and storage.", machine.machineName)) {
            NavRow(L("Storage"), value = total?.let(::herBytes), id = "her-storage", enabled = herAnswers(machine.her, "storage/usage") != false) { model.push(Route.HerStorage) }
            NavRow(L("Manage Configuration"), id = "her-console", enabled = reachable) { model.push(Route.HerConsole) }
        }
        section("off") {
            ButtonRow(L("Turn Off Her on %@…", machine.machineName), id = "her-turn-off", destructive = true, enabled = reachable) { turningOff = true }
        }
        listEnd()
    }
    // Her data stays unless the owner chooses to erase it too (docs/her-server.md §5.6).
    if (turningOff) {
        Alert(
            L("Turn off Her on “%@”?", machine.machineName),
            L("Her stops there and can no longer use your computers. Kept, her data stays, and she carries on when you turn her on again. Erasing deletes her assistants, conversations, memory, routines, files, connectors and model logins on %@, and can’t be undone.", machine.machineName),
            { turningOff = false },
            buttons = listOf(
                AlertButton(L("Cancel"), AlertButton.Role.CANCEL),
                AlertButton(L("Turn Off, Keep Her Data")) { turnOff(false) },
                AlertButton(L("Turn Off and Erase Her Data"), AlertButton.Role.DESTRUCTIVE) { turnOff(true) },
            ),
        )
    }
    if (addingMounted) PresentedSheet(adding, { adding = false }, id = "her-add-sheet") { HerAddSheet { adding = false } }
}

// Storage

/** Where Her's data is on her machine, that it is the only copy, and how much of each kind there is. Only to read. */
@Composable
fun HerStoragePage() {
    HerEnvironmentPage { chat, machine -> androidx.compose.runtime.key(chat) { HerStorageList(chat, machine) } }
}

/** A kind of her data: its name, what it holds, its colour in the bar. */
private data class HerStorageKind(val name: String, val about: String, val color: Color)

private fun herStorageKind(kind: String): HerStorageKind = when (kind) {
    "conversations" -> HerStorageKind(L("Conversations"), L("Every conversation, with its tools’ full output"), Color(0.35f, 0.41f, 0.81f))
    "sent" -> HerStorageKind(L("Files Sent to You"), L("A copy of each file an assistant sent you, as it was when sent; the same content is kept once"), Color(0.15f, 0.58f, 0.55f))
    "files" -> HerStorageKind(L("Files"), L("What assistants and conversations made"), Color(0.77f, 0.53f, 0.12f))
    "browser" -> HerStorageKind(L("Browser"), L("The built-in browser’s sign-ins and downloads"), Color(0.56f, 0.36f, 0.84f))
    "cache" -> HerStorageKind(L("Cache"), L("Model lists, connectors’ tools, icons and logs; fetched again when gone"), Color(0.54f, 0.55f, 0.6f))
    "trash" -> HerStorageKind(L("Deleted Conversations"), L("Moved aside when deleted, and not removed on their own"), Color(0.9f, 0.28f, 0.3f))
    "memory" -> HerStorageKind(L("Memory"), L("What each assistant remembers about you and your work"), Color(0.91f, 0.31f, 0.55f))
    else -> HerStorageKind(L("Settings and Other"), L("Settings, skills, routines and the rest"), Color(0.23f, 0.59f, 0.32f))
}

@Composable
private fun HerStorageList(chat: HerChat, machine: HerMachine) {
    val model = LocalModel.current
    val context = LocalContext.current
    val p = colors
    var storage by remember { mutableStateOf<HerStorage?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    val reachable = herReachable(machine)
    LaunchedEffect(reachable) {
        if (!reachable) return@LaunchedEffect
        try { storage = chat.abilities.storage() } catch (e: CancellationException) { throw e } catch (e: Exception) { failed = e.message ?: "" }
    }
    val s = storage
    val f = failed
    Page(L("Storage"), Modifier.testTag("her-storage-page")) {
        when {
            s != null -> {
                item(key = "bar") {
                    BoxWithConstraints(Modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, top = 22.dp, bottom = 4.dp).height(10.dp).clip(androidx.compose.foundation.shape.CircleShape).clearAndSetSemantics {}) {
                        val room = maxWidth - (2 * s.parts.size).dp
                        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                            for (part in s.bySize.filter { it.bytes > 0 }) {
                                Box(Modifier.width(maxOf(3.dp, room * (part.bytes.toFloat() / maxOf(s.total, 1L).toFloat()))).height(10.dp).background(herStorageKind(part.kind).color))
                            }
                        }
                    }
                }
                section("parts", L("What It Holds · %@ in All", herBytes(s.total)), L("Counted each time this page opens.")) {
                    for (part in s.bySize) {
                        val k = herStorageKind(part.kind)
                        ListRow(Modifier.semantics(mergeDescendants = true) {}) {
                            Box(Modifier.size(10.dp).background(k.color, Rounded(3.dp)))
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                T(k.name, style = Type.body)
                                T(k.about, style = Type.footnote, color = p.secondaryLabel)
                            }
                            T(herBytes(part.bytes), style = Type.body.copy(fontFeatureSettings = "tnum"), color = p.secondaryLabel)
                        }
                    }
                }
                section(
                    "location", L("Location"),
                    L("This folder is the only copy of Her’s assistants, conversations, memory and the files they make. The relay and your other devices don’t keep it, so include it in this computer’s backups. Erasing Her’s data deletes it."),
                ) {
                    ListRow {
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            SelectionContainer { T(s.home, style = Type.body.monospaced) }
                            T(if (s.custom) L("Chosen with HER_HOME") else L("The default location"), style = Type.footnote, color = p.secondaryLabel)
                        }
                        SmallButton(L("Copy Path")) {
                            copyText(context, s.home, model)
                            model.show(L("Path copied"))
                        }
                    }
                }
            }
            f != null -> section("failed") { ListRow { T(f, style = Type.body, color = p.secondaryLabel) } }
            else -> section("loading") { ListRow { Box(Modifier.weight(1f), contentAlignment = Alignment.Center) { ActivityIndicator() } } }
        }
        listEnd()
    }
}

// Console

/**
 * The environment's console (docs/her-server.md §10): the web page that manages it, served by this phone on a
 * loopback address under a token and reaching the machine through the tunnel, as the Mac's console window does. It
 * opens once the owner is known to hold the phone. The page stays on the console: a sign-in's page and other https
 * links open in the browser.
 */
@Composable
fun HerConsolePage() {
    HerEnvironmentPage { chat, machine -> androidx.compose.runtime.key(chat) { HerConsoleView(chat, machine) } }
}

@Composable
private fun HerConsoleView(chat: HerChat, machine: HerMachine) {
    val model = LocalModel.current
    var url by remember { mutableStateOf<URI?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        if (url != null) return@LaunchedEffect
        if (!model.holdsOwnerKey() || !Authentication.confirm(L("Manage %@", machine.machineName))) {
            model.pop()
            return@LaunchedEffect
        }
        try { url = chat.consoleURL() } catch (e: CancellationException) { throw e } catch (e: Exception) { failed = e.message ?: "" }
    }
    val u = url
    val f = failed
    Page(machine.machineName, Modifier.testTag("her-console-page")) {
        item(key = "body") {
            when {
                u != null -> Unit
                f != null -> Unavailable("exclamationmark.triangle", L("Can’t Open the Console"), f, Modifier.padding(top = 120.dp))
                else -> Box(Modifier.fillMaxWidth().padding(top = 160.dp), contentAlignment = Alignment.Center) { ActivityIndicator() }
            }
        }
    }
    // Over the page's list, under its bar: the web page scrolls itself.
    if (u != null) {
        Box(Modifier.fillMaxSize().padding(top = (if (io.hermesh.android.ui.LocalSystemBars.current) androidx.compose.foundation.layout.WindowInsets.statusBars.asPaddingValues().calculateTopPadding() else 0.dp) + io.hermesh.android.ui.BarHeight)) { HerConsoleWeb(u) }
    }
}

/** The console in a web view: it stays on its own origin, and https links open in the browser. Nothing it keeps outlives it. */
@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun HerConsoleWeb(url: URI) {
    val context = LocalContext.current
    val appScope = LocalModel.current.scope
    fun inConsole(u: android.net.Uri): Boolean = u.scheme == url.scheme && u.host == url.host && u.port == url.port
    fun outside(u: android.net.Uri) {
        if (u.scheme == "https") runCatching { context.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW, u).addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)) }
    }
    val web = remember {
        // Inspectable from a computer, as iOS's (isInspectable), in a build made to debug.
        if (io.hermesh.android.BuildConfig.DEBUG) WebView.setWebContentsDebuggingEnabled(true)
        WebView(context).apply {
            // As tall as its place: wrapping its content, the page's height: 100% would come to nothing.
            layoutParams = android.view.ViewGroup.LayoutParams(android.view.ViewGroup.LayoutParams.MATCH_PARENT, android.view.ViewGroup.LayoutParams.MATCH_PARENT)
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.setSupportMultipleWindows(true)
            settings.javaScriptCanOpenWindowsAutomatically = true
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                    val u = request.url
                    if (inConsole(u) || u.scheme == "about") return false
                    outside(u)
                    return true
                }
            }
            webChromeClient = object : WebChromeClient() {
                // window.open: a sign-in's page, or a link the console opens apart. Its address is read from a page
                // that is never shown, and opened in the browser, which shares the browser's sign-ins; the core on this
                // phone catches its redirect.
                override fun onCreateWindow(view: WebView, isDialog: Boolean, isUserGesture: Boolean, resultMsg: Message): Boolean {
                    val catcher = WebView(view.context)
                    catcher.webViewClient = object : WebViewClient() {
                        override fun shouldOverrideUrlLoading(v: WebView, request: WebResourceRequest): Boolean {
                            opened(request.url)
                            return true
                        }

                        override fun onPageStarted(v: WebView, address: String?, favicon: Bitmap?) {
                            address?.let { opened(android.net.Uri.parse(it)) }
                        }

                        private var done = false

                        private fun opened(u: android.net.Uri) {
                            if (done) return
                            done = true
                            if (u.scheme == "https") appScope.launch { HerBrowser.open(URI(u.toString())) {} }
                            catcher.stopLoading()
                            catcher.destroy()
                        }
                    }
                    (resultMsg.obj as WebView.WebViewTransport).webView = catcher
                    resultMsg.sendToTarget()
                    return true
                }
            }
            contentDescription = "her-console-web"
            loadUrl(url.toString())
        }
    }
    DisposableEffect(web) {
        onDispose {
            web.stopLoading()
            web.clearCache(true)
            web.clearHistory()
            WebStorage.getInstance().deleteAllData()
            CookieManager.getInstance().removeAllCookies(null)
            web.destroy()
        }
    }
    AndroidView({ web }, Modifier.fillMaxSize().testTag("her-console-web"))
}

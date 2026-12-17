package io.hermesh.android.sheets

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import hermesh.session.v1.SessionOuterClass.AutoApprovalSettings
import hermesh.session.v1.SessionOuterClass.AutoApprovalSlot
import io.hermesh.android.LocalModel
import io.hermesh.android.getAutoApproval
import io.hermesh.android.setAutoApproval
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.Page
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.tap
import io.hermesh.kit.L
import kotlinx.coroutines.launch

/**
 * 自动审批。保存时写 hermeshd 的配置文件。
 * HERMESH_AUTO_APPROVAL=off 会盖过文件，文件里的模式仍保留。
 */
@Composable
fun AutoApprovalPage() {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var settings by remember { mutableStateOf(AutoApprovalSettings.getDefaultInstance()) }
    var extra by remember { mutableStateOf("") }
    var prefixes by remember { mutableStateOf("") }
    var loaded by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val machine = model.devices.firstOrNull()?.machineId ?: model.machines.firstOrNull()?.machineId ?: ""

    fun save(next: AutoApprovalSettings, branches: String = extra, prefixText: String = prefixes) {
        if (!loaded || model.isDemo) return
        val api = model.api ?: return
        val locked = listOf("main", "master")
        val more = branches.split(',', ' ', '\n').map { it.trim() }.filter { it.isNotEmpty() && it !in locked }
        val built = next.toBuilder()
            .clearProtectedBranches().addAllProtectedBranches(locked + more)
            .clearAllowPrefixes().addAllAllowPrefixes(prefixText.split('\n').map { it.trim() }.filter { it.isNotEmpty() })
            .build()
        scope.launch {
            try {
                settings = api.setAutoApproval(machine, built)
                error = ""
            } catch (_: Exception) {
                error = L("Could not load auto-approval settings.")
            }
        }
    }

    LaunchedEffect(machine) {
        val api = model.api
        if (model.isDemo || api == null) {
            loaded = true
            return@LaunchedEffect
        }
        try {
            val got = api.getAutoApproval(machine)
            settings = got
            extra = got.protectedBranchesList.filter { it != "main" && it != "master" }.joinToString(", ")
            prefixes = got.allowPrefixesList.joinToString("\n")
            error = ""
        } catch (_: Exception) {
            error = L("Could not load auto-approval settings.")
        }
        loaded = true
    }

    Page(L("Auto-approval")) {
        item {
            Column(Modifier.fillMaxWidth().padding(16.dp)) {
                if (error.isNotEmpty()) T(error, color = colors.red)
                if (settings.killedByEnv) T(L("HERMESH_AUTO_APPROVAL=off forces this off."), color = colors.secondaryLabel)
                ModeRow(settings.mode.ifEmpty { "off" }) { mode ->
                    val next = settings.toBuilder().setMode(mode).build()
                    settings = next
                    save(next)
                }
                T(modeNote(settings.mode), style = Type.footnote, color = colors.secondaryLabel)
                Num("Threshold", settings.threshold.toString()) { settings = settings.toBuilder().setThreshold(it.toDoubleOrNull() ?: 0.9).build(); save(settings) }
                Num("Timeout (ms)", settings.attemptTimeoutMs.toString()) { settings = settings.toBuilder().setAttemptTimeoutMs(it.toIntOrNull() ?: 1500).build(); save(settings) }
                Num("Retries", settings.maxRetries.toString()) { settings = settings.toBuilder().setMaxRetries(it.toIntOrNull() ?: 2).build(); save(settings) }
                Num("Budget (ms)", settings.budgetMs.toString()) { settings = settings.toBuilder().setBudgetMs(it.toIntOrNull() ?: 8000).build(); save(settings) }
                T(L("main and master stay protected."), style = Type.footnote, color = colors.secondaryLabel)
                Num("Protected branches", extra) { extra = it; save(settings, branches = it) }
                Num("Allow prefixes", prefixes) { prefixes = it; save(settings, prefixText = it) }
                T(L("The config file is the source of truth. Saving here writes that file."), style = Type.footnote, color = colors.secondaryLabel)
                Chain(L("Judge models"), settings.judgeList, "typesafe", listOf("typesafe", "openrouter", "systemone", "bailian")) { slots ->
                    settings = settings.toBuilder().clearJudge().addAllJudge(slots).build()
                    save(settings)
                }
                Chain(L("Summarizer"), settings.summarizerList, "openai-compatible", listOf("openai-compatible")) { slots ->
                    settings = settings.toBuilder().clearSummarizer().addAllSummarizer(slots).build()
                    save(settings)
                }
                if (loaded) T(L("Shadow %u, dangerous %u", settings.shadowCount, settings.shadowDangerous), style = Type.footnote, color = colors.secondaryLabel)
            }
        }
    }
}

@Composable
private fun ModeRow(mode: String, onPick: (String) -> Unit) {
    Column {
        for (item in listOf("off" to L("Off"), "shadow" to L("Shadow"), "enforce" to L("Enforce"))) {
            T(
                if (mode == item.first) "✓ ${item.second}" else item.second,
                Modifier.fillMaxWidth().padding(vertical = 6.dp).tap(id = "auto-approval-${item.first}", onClick = { onPick(item.first) }),
                style = Type.body,
            )
        }
    }
}

@Composable
private fun Num(label: String, value: String, onChange: (String) -> Unit) {
    T(L(label), style = Type.footnote, color = colors.secondaryLabel)
    Field(value, onChange, L(label), keyboard = if (label == "Protected branches" || label == "Allow prefixes") KeyboardType.Text else KeyboardType.Decimal)
}

@Composable
private fun Chain(title: String, slots: List<AutoApprovalSlot>, provider: String, providers: List<String>, onChange: (List<AutoApprovalSlot>) -> Unit) {
    T(title, style = Type.headline, modifier = Modifier.padding(top = 12.dp))
    slots.forEachIndexed { i, slot ->
        val choices = if (slot.provider.isNotEmpty() && slot.provider !in providers) providers + slot.provider else providers
        Column(Modifier.padding(vertical = 6.dp)) {
            T(L("Provider"), style = Type.footnote, color = colors.secondaryLabel)
            for (name in choices) {
                val mark = if (name == slot.provider) "✓ $name" else name
                T(mark, Modifier.fillMaxWidth().tap(id = "auto-approval-provider-$i-$name") { onChange(slots.replace(i) { s -> s.toBuilder().setProvider(name).build() }) })
            }
            Field(slot.model, { onChange(slots.replace(i) { s -> s.toBuilder().setModel(it).build() }) }, if (slot.provider == "bailian") "decision-model" else L("Model"))
            Field(slot.baseUrl, { onChange(slots.replace(i) { s -> s.toBuilder().setBaseUrl(it).build() }) }, if (slot.provider == "bailian") "https://<WorkspaceId>.cn-beijing.maas.aliyuncs.com" else L("Base URL"))
            Field(slot.apiKeyEnv, { onChange(slots.replace(i) { s -> s.toBuilder().setApiKeyEnv(it).build() }) }, if (slot.provider == "bailian") "DASHSCOPE_API_KEY" else L("API key variable"))
            if (slot.leavesMachine) T(L("This model call leaves this computer."), style = Type.footnote, color = colors.secondaryLabel)
            T(L("Remove"), Modifier.tap(id = "auto-approval-remove-$i") { onChange(slots.filterIndexed { j, _ -> j != i }) })
            if (i > 0) T("↑", Modifier.tap { onChange(slots.swap(i, i - 1)) })
            if (i + 1 < slots.size) T("↓", Modifier.tap { onChange(slots.swap(i, i + 1)) })
        }
    }
    T(L("Add model"), Modifier.padding(vertical = 8.dp).tap(id = "auto-approval-add") {
        onChange(slots + AutoApprovalSlot.newBuilder().setProvider(provider).build())
    })
}

private fun modeNote(mode: String) = when (mode) {
    "shadow" -> L("Shadow records the judge and still asks you.")
    "enforce" -> L("Enforce lets the judge allow or deny. Uncertain actions still ask you.")
    else -> L("When off, every tool approval waits for you.")
}

private fun List<AutoApprovalSlot>.replace(i: Int, edit: (AutoApprovalSlot) -> AutoApprovalSlot) =
    mapIndexed { j, s -> if (j == i) edit(s) else s }

private fun List<AutoApprovalSlot>.swap(i: Int, j: Int): List<AutoApprovalSlot> {
    val next = toMutableList()
    val tmp = next[i]
    next[i] = next[j]
    next[j] = tmp
    return next
}

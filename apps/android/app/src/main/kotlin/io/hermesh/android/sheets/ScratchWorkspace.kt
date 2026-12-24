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
import androidx.compose.ui.unit.dp
import hermesh.session.v1.SessionOuterClass.ScratchWorkspaceSettings
import io.hermesh.android.LocalModel
import io.hermesh.android.getScratchWorkspace
import io.hermesh.android.setScratchWorkspace
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.Page
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.tap
import io.hermesh.kit.L
import kotlinx.coroutines.launch

/** 临时工作区：独立目录开关和前缀。保存时写 hermeshd 的配置文件。 */
@Composable
fun ScratchWorkspacePage() {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var uniqueDirs by remember { mutableStateOf(true) }
    var prefix by remember { mutableStateOf("~/.her/workspace") }
    var expanded by remember { mutableStateOf("") }
    var loaded by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val machine = model.devices.firstOrNull()?.machineId ?: model.machines.firstOrNull()?.machineId ?: ""

    fun save(nextUnique: Boolean = uniqueDirs, nextPrefix: String = prefix) {
        if (!loaded || model.isDemo) return
        val api = model.api ?: return
        scope.launch {
            try {
                val saved = api.setScratchWorkspace(
                    machine,
                    ScratchWorkspaceSettings.newBuilder()
                        .setPrefix(nextPrefix.trim())
                        .setUniqueDirs(nextUnique)
                        .build(),
                )
                uniqueDirs = saved.uniqueDirs
                prefix = saved.prefix.ifEmpty { "~/.her/workspace" }
                expanded = saved.expandedPath
                error = ""
            } catch (_: Exception) {
                error = L("Could not save temporary workspace settings.")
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
            val got = api.getScratchWorkspace(machine)
            uniqueDirs = got.uniqueDirs
            prefix = got.prefix.ifEmpty { "~/.her/workspace" }
            expanded = got.expandedPath
            error = ""
        } catch (_: Exception) {
            error = L("Could not load temporary workspace settings.")
        }
        loaded = true
    }

    Page(L("Temporary Workspace")) {
        item {
            Column(Modifier.fillMaxWidth().padding(16.dp)) {
                if (error.isNotEmpty()) T(error, color = colors.red)
                T(
                    if (uniqueDirs) "✓ ${L("Unique folder per session")}" else L("Unique folder per session"),
                    Modifier.fillMaxWidth().padding(vertical = 6.dp).tap(id = "scratch-workspace-unique-dirs") {
                        uniqueDirs = !uniqueDirs
                        save(nextUnique = uniqueDirs)
                    },
                )
                T(
                    L("On by default. Turn off to reuse the original shared scratch folder."),
                    style = Type.footnote,
                    color = colors.secondaryLabel,
                )
                T(L("Folder prefix"), style = Type.footnote, color = colors.secondaryLabel)
                Field(prefix, { prefix = it }, L("Folder prefix"), enabled = uniqueDirs)
                T(
                    if (uniqueDirs) {
                        L("Default ~/.her/workspace. Accepts ~, \$HOME, or an absolute path. Leave empty and save to restore the default.")
                    } else {
                        L("New temporary workspaces share the original scratch folder.")
                    },
                    style = Type.footnote,
                    color = colors.secondaryLabel,
                )
                T(L("Save"), Modifier.padding(top = 12.dp).tap(id = "scratch-workspace-save", onClick = { save() }))
                if (uniqueDirs && expanded.isNotEmpty()) {
                    T(expanded, style = Type.footnote, color = colors.secondaryLabel)
                }
            }
        }
    }
}

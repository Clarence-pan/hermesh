package io.hermesh.android.session

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import io.hermesh.android.AppModel
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.ListRow
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.tap
import io.hermesh.kit.L
import io.hermesh.sessions.ProjectRef
import io.hermesh.sessions.filterProjectMentions
import io.hermesh.sessions.projectMention
import io.hermesh.sessions.projectRefsOf

fun citeProjects(model: AppModel): List<ProjectRef> =
    projectRefsOf(
        model.projects.map { Triple(it.machineId, it.projectId, it.description) },
        model.machines.map { it.machineId to it.machineName },
    )

/** 从 ＋ 打开的可搜索项目列表，每行标明环境。 */
@Composable
fun ProjectCiteList(projects: List<ProjectRef>, onPick: (ProjectRef) -> Unit) {
    var query by remember { mutableStateOf("") }
    val shown = filterProjectMentions(projects, query)
    Column(Modifier.fillMaxWidth().padding(16.dp).testTag("project-picker")) {
        T(L("Reference Project…"), style = Type.body)
        Field(query, { query = it }, L("Search projects"), Modifier.fillMaxWidth().padding(vertical = 8.dp), id = "project-picker-search")
        Column(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
            if (shown.isEmpty()) T(L("No matching projects"), style = Type.footnote, color = colors.secondaryLabel)
            for (project in shown) {
                ListRow(Modifier.testTag("project-pick-${project.machineId}-${project.projectId}"), onClick = { onPick(project) }) {
                    Column(Modifier.weight(1f)) {
                        T(projectMention(project, projects), style = Type.body)
                        T(project.machineName.ifEmpty { project.machineId }, style = Type.footnote, color = colors.secondaryLabel)
                    }
                }
            }
        }
    }
}

@Composable
fun ProjectSlashList(items: List<ProjectRef>, all: List<ProjectRef>, onPick: (ProjectRef) -> Unit) {
    Column(Modifier.fillMaxWidth().testTag("project-suggest")) {
        for (item in items.take(8)) {
            Column(Modifier.fillMaxWidth().tap(id = "project-suggest-${item.machineId}-${item.projectId}") { onPick(item) }.padding(horizontal = 8.dp, vertical = 6.dp)) {
                T(projectMention(item, all), style = Type.body)
                T(item.machineName.ifEmpty { item.machineId }, style = Type.footnote, color = colors.secondaryLabel)
            }
        }
    }
}

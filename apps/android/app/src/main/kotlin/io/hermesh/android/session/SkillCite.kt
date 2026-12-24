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
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.ListRow
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.tap
import io.hermesh.kit.L
import io.hermesh.sessions.HER_AGENT
import io.hermesh.sessions.SkillHint
import io.hermesh.sessions.SlashHint
import io.hermesh.sessions.filterSkills
import io.hermesh.sessions.insertMention
import io.hermesh.sessions.providerInstance
import io.hermesh.sessions.skillAgentKey
import io.hermesh.sessions.skillHints
import io.hermesh.sessions.skillMention

/** skills/list 里仍可用的条目，含项目级。 */
fun herCiteSkillsOf(j: io.hermesh.her.JSON?): List<SkillHint> =
    j?.get("skills")?.array.orEmpty().mapNotNull { item ->
        val name = item["name"].string ?: return@mapNotNull null
        if ((item["state"].string ?: "active") != "active") return@mapNotNull null
        SkillHint(name, item["description"].string ?: "", item["path"].string ?: "", item["scope"].string ?: "user")
    }

/** 从 ＋ 打开的可搜索 skills 列表。 */
@Composable
fun SkillCiteSheet(st: SessionPageState) {
    val inst = providerInstance(st.providers, st.selection.instanceId)
    val her = st.who == NewSessionWho.Her || st.selection.instanceId == HER_AGENT
    val agent = if (her) "her" else skillAgentKey(inst)
    SkillCiteList(if (her) st.herCiteSkills else skillHints(inst)) { skill ->
        st.editDraft(insertMention(st.draft, skillMention(agent, skill.name)))
        st.pickingSkills = false
    }
}

@Composable
fun SkillCiteList(skills: List<SkillHint>, onPick: (SkillHint) -> Unit) {
    var query by remember { mutableStateOf("") }
    val shown = filterSkills(skills, query)
    Column(Modifier.fillMaxWidth().padding(16.dp).testTag("skill-picker")) {
        T(L("Reference Skill…"), style = Type.body)
        Field(query, { query = it }, L("Search skills"), Modifier.fillMaxWidth().padding(vertical = 8.dp), id = "skill-picker-search")
        Column(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
            if (shown.isEmpty()) T(L("No matching skills"), style = Type.footnote, color = colors.secondaryLabel)
            for (skill in shown) {
                ListRow(Modifier.testTag("skill-pick-${skill.name}"), onClick = { onPick(skill) }) {
                    Column(Modifier.weight(1f)) {
                        T(skill.name, style = Type.body)
                        if (skill.description.isNotEmpty()) T(skill.description, style = Type.footnote, color = colors.secondaryLabel)
                    }
                    if (skill.source.isNotEmpty()) T(skill.source, style = Type.footnote, color = colors.secondaryLabel)
                }
            }
        }
    }
}

@Composable
fun SkillSlashList(items: List<SlashHint>, onPick: (SlashHint) -> Unit) {
    Column(Modifier.fillMaxWidth().testTag("skill-suggest")) {
        for (item in items.take(8)) {
            Column(Modifier.fillMaxWidth().tap(id = "skill-suggest-${item.kind}") { onPick(item) }.padding(horizontal = 8.dp, vertical = 6.dp)) {
                T(if (item.kind == "skill") item.mention else item.label, style = Type.body)
                if (item.desc.isNotEmpty()) T(item.desc, style = Type.footnote, color = colors.secondaryLabel)
                if (item.kind == "skill" && item.source.isNotEmpty()) T(item.source, style = Type.footnote, color = colors.secondaryLabel)
            }
        }
    }
}

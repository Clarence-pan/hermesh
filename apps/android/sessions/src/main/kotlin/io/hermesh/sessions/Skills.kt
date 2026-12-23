package io.hermesh.sessions

import hermesh.session.v1.SessionOuterClass.ProviderInstance

// 输入框引用 skill：按 agent 选用各自的写法，并做名称/描述过滤。A port of HermeshSessions/Skills.swift.

data class SkillHint(val name: String, val description: String, val path: String = "", val source: String = "")

data class SlashHint(val label: String, val desc: String, val kind: String, val mention: String, val source: String = "")

/** Her、Pi 与 OMP 用 `/skill:name`，Codex 用 `$name`，其余 coding agent 用 `/name`。 */
fun skillMention(agent: String, name: String): String = when (agent) {
    "her", "pi", "omp" -> "/skill:$name"
    "codex" -> "$$name"
    else -> "/$name"
}

fun skillAgentKey(inst: ProviderInstance?): String {
    if (inst == null) return ""
    if (inst.driver == "her" || inst.instanceId == "her") return "her"
    if (inst.driver == "acp" && inst.acpFlavor.isNotEmpty()) return inst.acpFlavor
    return inst.driver.ifEmpty { inst.instanceId }
}

fun skillHints(inst: ProviderInstance?): List<SkillHint> =
    inst?.skillsList.orEmpty().filter { it.name.isNotEmpty() }.map {
        SkillHint(it.name, it.description.ifEmpty { it.path }, it.path, it.source)
    }

fun fuzzyMatch(text: String, query: String): Boolean {
    val t = text.lowercase()
    val q = query.lowercase().trim()
    if (q.isEmpty()) return true
    if (q in t) return true
    var i = 0
    for (ch in t) {
        if (ch == q[i]) i += 1
        if (i == q.length) return true
    }
    return false
}

fun filterSkills(skills: List<SkillHint>, query: String): List<SkillHint> {
    val q = query.lowercase().trim()
    return skills.filter { fuzzyMatch(it.name, query) || q in it.description.lowercase() }
}

/** 输入以 `/` 开头且尚未出现空格时，取出过滤词。 */
fun slashQuery(text: String): String? {
    if (!text.startsWith("/") || text.any { it.isWhitespace() }) return null
    return text.drop(1)
}

fun filterSlashHints(hints: List<SlashHint>, query: String): List<SlashHint> {
    val q = query.lowercase().trim()
    return hints.filter { fuzzyMatch(it.label, query) || fuzzyMatch(it.mention, query) || q in it.desc.lowercase() }
}

fun insertMention(text: String, mention: String): String {
    val token = if (mention.endsWith(" ")) mention else "$mention "
    if (slashQuery(text) != null) return token
    val trimmed = text.trimEnd()
    return if (trimmed.isEmpty()) token else "$trimmed $token"
}

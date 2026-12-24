package io.hermesh.sessions

// `@` 引用项目：按 machineId + projectId 定位。A port of HermeshSessions/ProjectMentions.swift.

data class ProjectRef(
    val machineId: String,
    val machineName: String,
    val projectId: String,
    val description: String = "",
) {
    val id: String get() = "$machineId\u0000$projectId"
}

data class ProjectMentionHit(val start: Int, val query: String)

private fun machineToken(p: ProjectRef, projects: List<ProjectRef>): String {
    val name = p.machineName.trim()
    val taken = projects.any { it.machineId != p.machineId && it.machineName.trim().equals(name, ignoreCase = true) }
    if (name.isNotEmpty() && name.none { it.isWhitespace() } && '/' !in name && !taken) return name
    return p.machineId
}

fun projectNameShared(projects: List<ProjectRef>, projectId: String): Boolean =
    projects.filter { it.projectId == projectId }.map { it.machineId }.toSet().size > 1

/** 名字唯一用 `@foo`，重名用 `@机器/foo`。 */
fun projectMention(p: ProjectRef, projects: List<ProjectRef>): String {
    if (!projectNameShared(projects, p.projectId)) return "@${p.projectId}"
    return "@${machineToken(p, projects)}/${p.projectId}"
}

fun projectMentionLabel(p: ProjectRef, projects: List<ProjectRef>): String {
    if (!projectNameShared(projects, p.projectId)) return p.projectId
    val env = p.machineName.trim().ifEmpty { p.machineId }
    return "${p.projectId} · $env"
}

fun projectRefsOf(
    projects: List<Triple<String, String, String>>,
    machines: List<Pair<String, String>>,
): List<ProjectRef> {
    val names = machines.associate { it.first to it.second.ifEmpty { it.first } }
    return projects.mapNotNull { (machineId, projectId, description) ->
        if (machineId.isEmpty() || projectId.isEmpty()) null
        else ProjectRef(machineId, names[machineId] ?: machineId, projectId, description)
    }
}

/** 光标前若是 `@` 或 `@query`（`@` 在开头或空白之后），取出过滤词。 */
fun projectQuery(text: String, caret: Int = text.length): ProjectMentionHit? {
    val at = caret.coerceIn(0, text.length)
    var i = at
    while (i > 0 && !text[i - 1].isWhitespace() && text[i - 1] != '@') i -= 1
    if (i == 0 || text[i - 1] != '@') return null
    val start = i - 1
    if (start > 0 && !text[start - 1].isWhitespace()) return null
    return ProjectMentionHit(start, text.substring(i, at))
}

fun filterProjectMentions(projects: List<ProjectRef>, query: String): List<ProjectRef> {
    val q = query.lowercase().trim()
    return projects.filter { p ->
        if (q.isEmpty()) true
        else {
            val mention = projectMention(p, projects).drop(1)
            fuzzyMatch(p.projectId, query) || fuzzyMatch(p.machineName, query) || fuzzyMatch(p.machineId, query) ||
                fuzzyMatch(mention, query) || q in p.description.lowercase()
        }
    }
}

fun insertProjectMention(text: String, start: Int, caret: Int, mention: String): Pair<String, Int> {
    val from = start.coerceIn(0, text.length)
    val to = caret.coerceIn(from, text.length)
    val token = if (mention.endsWith(" ")) mention else "$mention "
    return text.substring(0, from) + token + text.substring(to) to from + token.length
}

private fun findMachine(projects: List<ProjectRef>, key: String): String? {
    val want = key.lowercase()
    projects.firstOrNull { it.machineId.lowercase() == want }?.let { return it.machineId }
    val named = projects.filter { it.machineName.lowercase() == want }.map { it.machineId }.toSet()
    return named.singleOrNull()
}

private fun resolveToken(token: String, projects: List<ProjectRef>): ProjectRef? {
    val slash = token.indexOf('/')
    if (slash > 0 && slash < token.length - 1) {
        val machineId = findMachine(projects, token.substring(0, slash)) ?: return null
        val projectId = token.substring(slash + 1)
        val hits = projects.filter { it.machineId == machineId && it.projectId == projectId }
        return hits.singleOrNull()
    }
    val hits = projects.filter { it.projectId == token }
    // 重名时绝不按名字展开成全部环境。
    return hits.singleOrNull()
}

private val mentionRE = Regex("""(^|[\s])@([^\s@]+)""")

fun resolveProjectMentions(text: String, projects: List<ProjectRef>): List<ProjectRef> {
    val out = mutableListOf<ProjectRef>()
    val seen = mutableSetOf<String>()
    for (m in mentionRE.findAll(text)) {
        val hit = resolveToken(m.groupValues[2], projects) ?: continue
        val key = "${hit.machineId}\u0000${hit.projectId}"
        if (!seen.add(key)) continue
        out += hit
    }
    return out
}

/** 已发送消息：重名引用带上环境名。 */
fun displayProjectMentions(text: String, projects: List<ProjectRef>): String =
    mentionRE.replace(text) { m ->
        val lead = m.groupValues[1]
        val token = m.groupValues[2]
        val hit = resolveToken(token, projects)
        if (hit != null && projectNameShared(projects, hit.projectId)) "$lead@${projectMentionLabel(hit, projects)}"
        else m.value
    }

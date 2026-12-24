package io.hermesh.sessions

import io.hermesh.kit.MemoryPrefs
import io.hermesh.kit.Prefs
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

// 常用语：slug 校验、`$` 唤起与展开。A port of HermeshSessions/Snippets.swift.

data class Snippet(val slug: String, val content: String)

data class SnippetHit(val start: Int, val query: String)

private fun isSnippetSlugChar(ch: Char): Boolean =
    ch.isLetterOrDigit() || ch == '_' || ch == '-'

/** 去掉首尾空白和多余的 `$` 前缀。 */
fun normalizeSlug(raw: String): String = raw.trim().trimStart('$').trim()

fun validSlug(slug: String): Boolean = slug.isNotEmpty() && slug.all(::isSnippetSlugChar)

fun cleanSnippet(slug: String, content: String): Snippet? {
    val clean = normalizeSlug(slug)
    if (!validSlug(clean) || content.isEmpty()) return null
    return Snippet(clean, content)
}

fun uniqueSnippets(list: List<Snippet>): List<Snippet> {
    val seen = LinkedHashMap<String, Snippet>()
    for (item in list) {
        val clean = cleanSnippet(item.slug, item.content) ?: continue
        seen[clean.slug] = clean
    }
    return seen.values.toList()
}

fun snippetPreview(content: String, max: Int = 80): String {
    val one = content.replace(Regex("\\s+"), " ").trim()
    return if (one.length <= max) one else one.take(max) + "…"
}

fun filterSnippets(snippets: List<Snippet>, query: String): List<Snippet> {
    val q = query.lowercase().trim()
    return snippets.filter { fuzzyMatch(it.slug, query) || q in it.content.lowercase() }
}

/** 光标前若是 `$` 或 `$slug`（`$` 在开头或空白之后），取出过滤词。 */
fun snippetQuery(text: String, caret: Int = text.length): SnippetHit? {
    val at = caret.coerceIn(0, text.length)
    var i = at
    while (i > 0 && isSnippetSlugChar(text[i - 1])) i -= 1
    if (i == 0 || text[i - 1] != '$') return null
    val start = i - 1
    if (start > 0 && !text[start - 1].isWhitespace()) return null
    return SnippetHit(start, text.substring(i, at))
}

fun expandSnippet(text: String, start: Int, caret: Int, content: String): Pair<String, Int> {
    val from = start.coerceIn(0, text.length)
    val to = caret.coerceIn(from, text.length)
    return text.substring(0, from) + content + text.substring(to) to from + content.length
}

fun insertSnippet(text: String, caret: Int, content: String): Pair<String, Int> {
    val at = caret.coerceIn(0, text.length)
    return expandSnippet(text, at, at, content)
}

/** 本机保存的常用语，与 composer 选项同一层设备偏好。 */
class SnippetStore(private val prefs: Prefs = MemoryPrefs(), private val storageKey: String = DEFAULT_STORAGE_KEY) {
    companion object {
        const val DEFAULT_STORAGE_KEY = "prompt-snippets"
        private val json = Json { ignoreUnknownKeys = true }
    }

    @Serializable
    private data class Row(val slug: String, val content: String)

    fun list(): List<Snippet> {
        val raw = prefs.string(storageKey) ?: return emptyList()
        val rows = runCatching { json.decodeFromString(ListSerializer(Row.serializer()), raw) }.getOrDefault(emptyList())
        return uniqueSnippets(rows.map { Snippet(it.slug, it.content) })
    }

    fun save(list: List<Snippet>): List<Snippet> {
        val clean = uniqueSnippets(list)
        prefs.set(storageKey, json.encodeToString(ListSerializer(Row.serializer()), clean.map { Row(it.slug, it.content) }))
        return clean
    }
}

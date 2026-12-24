package io.hermesh.android.sheets

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import io.hermesh.android.AppPrefs
import io.hermesh.android.ui.Field
import io.hermesh.android.ui.ListRow
import io.hermesh.android.ui.Page
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.tap
import io.hermesh.kit.L
import io.hermesh.sessions.SnippetStore
import io.hermesh.sessions.cleanSnippet
import io.hermesh.sessions.normalizeSlug
import io.hermesh.sessions.snippetPreview
import io.hermesh.sessions.validSlug

/** 本机常用语：列表、多行编辑、删除。 */
@Composable
fun SnippetsPage() {
    val store = remember { SnippetStore(AppPrefs) }
    var list by remember { mutableStateOf(store.list()) }
    var slug by remember { mutableStateOf("") }
    var content by remember { mutableStateOf("") }
    var editing by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf("") }

    fun commit() {
        val clean = normalizeSlug(slug)
        if (!validSlug(clean)) {
            error = L("Use letters, numbers, hyphens or underscores, and keep the slug unique.")
            return
        }
        if (content.isEmpty()) {
            error = L("Enter the snippet text.")
            return
        }
        if (list.any { it.slug == clean && it.slug != editing }) {
            error = L("That slug is already used.")
            return
        }
        val item = cleanSnippet(clean, content) ?: return
        val at = list.indexOfFirst { it.slug == editing }
        val next = if (at >= 0) {
            list.mapIndexed { i, row -> if (i == at) item else row }.filter { it.slug == clean || it.slug != editing }
        } else {
            list.filter { it.slug != clean } + item
        }
        list = store.save(next)
        slug = ""
        content = ""
        editing = null
        error = ""
    }

    Page(L("Snippets")) {
        item {
            Column(Modifier.fillMaxWidth().padding(16.dp).testTag("snippets-page")) {
                T(L("Short reusable instructions that are too small for a skill. Type \$slug in a composer, or insert one from +."), style = Type.footnote, color = colors.secondaryLabel)
                if (error.isNotEmpty()) T(error, color = colors.red)
                if (list.isEmpty()) T(L("No snippets yet."), style = Type.footnote, color = colors.secondaryLabel)
                for (item in list) {
                    ListRow(Modifier.testTag("snippet-row-${item.slug}"), onClick = {
                        editing = item.slug
                        slug = item.slug
                        content = item.content
                        error = ""
                    }) {
                        Column(Modifier.weight(1f)) {
                            T("$${item.slug}", style = Type.body)
                            T(snippetPreview(item.content), style = Type.footnote, color = colors.secondaryLabel)
                        }
                        T(L("Delete"), Modifier.tap(id = "snippet-delete-${item.slug}") {
                            list = store.save(list.filter { it.slug != item.slug })
                        }.padding(8.dp), style = Type.footnote, color = colors.red)
                    }
                }
                Field(slug, { slug = it }, L("Slug"), Modifier.fillMaxWidth().padding(top = 12.dp), id = "snippet-slug")
                BasicTextField(
                    content,
                    { content = it },
                    Modifier.fillMaxWidth().padding(vertical = 8.dp).testTag("snippet-content"),
                    textStyle = Type.body.copy(color = colors.label),
                    minLines = 4,
                )
                T(if (editing == null) L("Add Snippet") else L("Save"), Modifier.tap(id = "snippet-save") { commit() }.padding(vertical = 8.dp), style = Type.body, color = colors.accent)
            }
        }
    }
}

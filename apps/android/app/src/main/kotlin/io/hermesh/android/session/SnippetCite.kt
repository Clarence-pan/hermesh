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
import io.hermesh.sessions.Snippet
import io.hermesh.sessions.filterSnippets
import io.hermesh.sessions.snippetPreview

/** 从 ＋ 打开的可搜索常用语列表。 */
@Composable
fun SnippetCiteList(snippets: List<Snippet>, onPick: (Snippet) -> Unit) {
    var query by remember { mutableStateOf("") }
    val shown = filterSnippets(snippets, query)
    Column(Modifier.fillMaxWidth().padding(16.dp).testTag("snippet-picker")) {
        T(L("Insert Snippet…"), style = Type.body)
        Field(query, { query = it }, L("Search snippets"), Modifier.fillMaxWidth().padding(vertical = 8.dp), id = "snippet-picker-search")
        Column(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
            if (shown.isEmpty()) T(L("No matching snippets"), style = Type.footnote, color = colors.secondaryLabel)
            for (snippet in shown) {
                ListRow(Modifier.testTag("snippet-pick-${snippet.slug}"), onClick = { onPick(snippet) }) {
                    Column(Modifier.weight(1f)) {
                        T("$${snippet.slug}", style = Type.body)
                        T(snippetPreview(snippet.content), style = Type.footnote, color = colors.secondaryLabel)
                    }
                }
            }
        }
    }
}

@Composable
fun SnippetSlashList(items: List<Snippet>, onPick: (Snippet) -> Unit) {
    Column(Modifier.fillMaxWidth().testTag("snippet-suggest")) {
        for (item in items.take(8)) {
            Column(Modifier.fillMaxWidth().tap(id = "snippet-suggest-${item.slug}") { onPick(item) }.padding(horizontal = 8.dp, vertical = 6.dp)) {
                T("$${item.slug}", style = Type.body)
                T(snippetPreview(item.content), style = Type.footnote, color = colors.secondaryLabel)
            }
        }
    }
}

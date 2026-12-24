package io.hermesh.sessions

import io.hermesh.kit.MemoryPrefs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class SnippetsTest {
    @Test fun normalizeSlugStripsDollarAndSpace() {
        assertEquals("build", normalizeSlug("  \$build  "))
        assertEquals("构建", normalizeSlug("\$\$构建"))
    }

    @Test fun validSlugAllowsCjkAndRejectsSpaces() {
        assertEquals(true, validSlug("build"))
        assertEquals(true, validSlug("构建"))
        assertEquals(false, validSlug(""))
        assertEquals(false, validSlug("has space"))
    }

    @Test fun snippetQueryOpensForDollarToken() {
        assertEquals(SnippetHit(0, ""), snippetQuery("\$"))
        assertEquals(SnippetHit(0, "bui"), snippetQuery("\$bui"))
        assertEquals(SnippetHit(7, "构建"), snippetQuery("please \$构建"))
        assertNull(snippetQuery("a\$b"))
        assertNull(snippetQuery("\$build now"))
    }

    @Test fun expandSnippetKeepsNewlines() {
        val (text, caret) = expandSnippet("please \$bui", 7, 11, "Run tests\nthen ship")
        assertEquals("please Run tests\nthen ship", text)
        assertEquals(26, caret)
    }

    @Test fun snippetStorePersistsMultiline() {
        val prefs = MemoryPrefs()
        SnippetStore(prefs).save(listOf(Snippet("\$build", "one\ntwo")))
        assertEquals(listOf(Snippet("build", "one\ntwo")), SnippetStore(prefs).list())
    }
}

package io.hermesh.sessions

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ProjectMentionsTest {
    private val envA = ProjectRef("mac-a", "Environment A", "foo")
    private val envB = ProjectRef("mac-b", "Environment B", "foo")
    private val unique = ProjectRef("mac-a", "Environment A", "bar")
    private val all = listOf(envA, envB, unique)

    @Test fun projectQueryOpensForAtToken() {
        assertEquals(ProjectMentionHit(0, ""), projectQuery("@"))
        assertEquals(ProjectMentionHit(4, "fo"), projectQuery("see @fo"))
        assertNull(projectQuery("user@host"))
    }

    @Test fun selectingEnvironmentAResolvesOnlyThatProject() {
        val mention = projectMention(envA, all)
        assertEquals("@mac-a/foo", mention)
        val inserted = insertProjectMention("@", 0, 1, mention)
        assertEquals("@mac-a/foo ", inserted.first)
        assertEquals(listOf(envA), resolveProjectMentions(inserted.first, all))
    }

    @Test fun bareAmbiguousNameAttachesNothing() {
        assertTrue(resolveProjectMentions("please check @foo", all).isEmpty())
    }

    @Test fun uniqueProjectNameStillResolves() {
        assertEquals("@bar", projectMention(unique, all))
        assertEquals(listOf(unique), resolveProjectMentions("ship @bar", all))
    }

    @Test fun sentTextShowsEnvironmentForSharedNames() {
        assertEquals("look at @foo · Environment A", displayProjectMentions("look at @mac-a/foo", all))
    }
}

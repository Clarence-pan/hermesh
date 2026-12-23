package io.hermesh.sessions

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class SkillsTest {
    @Test fun skillMentionUsesEachAgentsOwnSyntax() {
        assertEquals("/skill:weekly", skillMention("her", "weekly"))
        assertEquals("/skill:review", skillMention("pi", "review"))
        assertEquals("\$lint", skillMention("codex", "lint"))
        assertEquals("/notes", skillMention("claude", "notes"))
        assertEquals("/skill:ship", skillMention("omp", "ship"))
    }

    @Test fun slashQueryOpensOnlyForALeadingSlash() {
        assertEquals("", slashQuery("/"))
        assertEquals("rev", slashQuery("/rev"))
        assertNull(slashQuery("/review now"))
        assertNull(slashQuery("see /review"))
    }

    @Test fun insertMentionReplacesASlashQuery() {
        assertEquals("/review ", insertMention("/rev", "/review"))
        assertEquals("please /skill:weekly ", insertMention("please", "/skill:weekly"))
    }

    @Test fun filterSkillsMatchesNameOrDescription() {
        val skills = listOf(
            SkillHint("review", "Check the diff"),
            SkillHint("deploy", "Ship to staging"),
        )
        assertEquals(listOf("deploy"), filterSkills(skills, "stag").map { it.name })
        assertEquals(listOf("review"), filterSkills(skills, "rev").map { it.name })
    }
}

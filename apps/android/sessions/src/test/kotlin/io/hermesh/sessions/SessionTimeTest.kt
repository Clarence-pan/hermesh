package io.hermesh.sessions

import java.time.LocalDate
import java.time.ZoneId
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class SessionTimeTest {
    private val zone: ZoneId = UTC

    private fun startOf(dayOffset: Long) = NOW.atZone(zone).toLocalDate().plusDays(dayOffset).atStartOfDay(zone).toInstant()

    @Test fun cutoffIsLocalMidnightIncludingToday() {
        val today = startOf(0)
        assertNull(sessionTimeCutoff(SessionTimeFilter.All, NOW, zone))
        assertEquals(today, sessionTimeCutoff(SessionTimeFilter.Today, NOW, zone))
        assertEquals(startOf(-2), sessionTimeCutoff(SessionTimeFilter.Days3, NOW, zone))
        assertEquals(startOf(-6), sessionTimeCutoff(SessionTimeFilter.Days7, NOW, zone))
        assertEquals(startOf(-29), sessionTimeCutoff(SessionTimeFilter.Days30, NOW, zone))
        // 跨年：1 月 2 日的「最近 3 天」从去年 12 月 31 日 0 点起。
        val year = LocalDate.of(2026, 1, 2).atTime(8, 0).atZone(zone).toInstant()
        val dec31 = LocalDate.of(2025, 12, 31).atStartOfDay(zone).toInstant()
        assertEquals(dec31, sessionTimeCutoff(SessionTimeFilter.Days3, year, zone))
    }

    @Test fun cutoffInstantIsIncluded() {
        val today = startOf(0)
        val on = session("on", IDLE).toBuilder().setUpdatedAt(ts(today)).build()
        val before = session("before", IDLE).toBuilder().setUpdatedAt(ts(today.minusMillis(1))).build()
        assertTrue(sessionInTimeFilter(on, SessionTimeFilter.Today, NOW, zone))
        assertFalse(sessionInTimeFilter(before, SessionTimeFilter.Today, NOW, zone))
        assertTrue(sessionInTimeFilter(before, SessionTimeFilter.Days3, NOW, zone))
    }

    @Test fun updatedWinsAndCreatedIsFallback() {
        val updatedOld = session("old", IDLE, -3 * 86400.0, -60.0)
        assertFalse(sessionInTimeFilter(updatedOld, SessionTimeFilter.Today, NOW, zone))
        assertTrue(sessionInTimeFilter(updatedOld, SessionTimeFilter.Days7, NOW, zone))

        val createdOnly = session("created", IDLE).toBuilder().clearUpdatedAt().setCreatedAt(ts(startOf(0).plusSeconds(3600))).build()
        assertTrue(sessionInTimeFilter(createdOnly, SessionTimeFilter.Today, NOW, zone))

        val neither = session("none", IDLE).toBuilder().clearUpdatedAt().clearCreatedAt().build()
        assertFalse(sessionInTimeFilter(neither, SessionTimeFilter.Today, NOW, zone))
        assertTrue(sessionInTimeFilter(neither, SessionTimeFilter.All, NOW, zone))
    }

    @Test fun pinnedUsesTheSameWindowAndAllKeepsEveryone() {
        val pinned = session("pin", IDLE, -40 * 86400.0).toBuilder().setPinned(true).build()
        val fresh = session("fresh", IDLE, -60.0)
        assertFalse(sessionInTimeFilter(pinned, SessionTimeFilter.Days30, NOW, zone))
        assertEquals(listOf("fresh"), filterSessionsByTime(listOf(pinned, fresh), SessionTimeFilter.Today, NOW, zone).map { it.sessionId })
        assertEquals(listOf("pin", "fresh"), filterSessionsByTime(listOf(pinned, fresh), SessionTimeFilter.All, NOW, zone).map { it.sessionId })
        assertEquals(SessionTimeFilter.All, SessionTimeFilter.of("nope"))
        assertEquals(SessionTimeFilter.Days7, SessionTimeFilter.of("7d"))
    }

    @Test fun emptyFlagIgnoresHiddenArchived() {
        val old = session("old", IDLE, -10 * 86400.0)
        val archived = session("arch", ARCHIVED, -10 * 86400.0)
        val fresh = session("fresh", IDLE, -60.0)
        assertTrue(timeFilterHidesAll(listOf(old), SessionTimeFilter.Today, NOW, false, zone))
        assertFalse(timeFilterHidesAll(listOf(fresh), SessionTimeFilter.Today, NOW, false, zone))
        assertFalse(timeFilterHidesAll(listOf(archived), SessionTimeFilter.Today, NOW, false, zone))
        assertTrue(timeFilterHidesAll(listOf(archived), SessionTimeFilter.Today, NOW, true, zone))
        assertFalse(timeFilterHidesAll(emptyList(), SessionTimeFilter.Today, NOW, false, zone))
        assertFalse(timeFilterHidesAll(listOf(old), SessionTimeFilter.All, NOW, false, zone))
    }
}

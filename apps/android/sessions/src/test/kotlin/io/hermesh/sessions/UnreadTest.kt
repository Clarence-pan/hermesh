package io.hermesh.sessions

import hermesh.session.v1.SessionOuterClass.FailureKind
import hermesh.session.v1.SessionOuterClass.HerSource
import hermesh.session.v1.SessionOuterClass.SessionStatus
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

// A port of UnreadTests.

private fun ms(d: Instant) = d.epochSecond * 1000.0 + d.nano / 1e6

private fun unreadSession(id: String, status: SessionStatus, updated: Double = -60.0, turns: Int = 0, agent: String = "claude", parent: String? = null, failure: FailureKind? = null) =
    session(id, status, updated, agent = agent) {
        progress = progress.toBuilder().setTurnCount(turns).apply { if (failure != null) lastFailure = Failure.newBuilder().setKind(failure).build() }.build()
        if (parent != null) lineage = lineage.toBuilder().setRelationship(HER_AGENT).setParentSessionId(parent).build()
    }

class UnreadTest {
    @Test fun bootstrapSeedsExistingIdleAndLightsUpAfterRunFinishes() {
        val oldDone = unreadSession("old", IDLE, -600.0, 2)
        val skewedDone = unreadSession("skew", IDLE, 30.0, 1)
        val active = unreadSession("run", RUNNING, -5.0, 1)
        val boot = reconcileSessionReadState(null, listOf(oldDone, skewedDone, active), NOW, foreground = true)
        assertTrue(boot.changed)
        assertEquals(ms(at(30.0)), boot.state.baselineMs)
        assertEquals(mapOf("old" to 2, "skew" to 1, "run" to 0), boot.state.seenTurns)
        assertTrue(unreadCompletedSessionIds(listOf(oldDone, skewedDone, active), boot.state).isEmpty())

        val finished = unreadSession("run", IDLE, 10.0, 1)
        val next = reconcileSessionReadState(boot.state, listOf(oldDone, skewedDone, finished), at(10.0), viewedSessionId = "old", foreground = true)
        assertEquals(setOf("run"), unreadCompletedSessionIds(listOf(oldDone, skewedDone, finished), next.state))
    }

    @Test fun aChannelPlacesConversationIsNamedAfterThePlaceAndNeverUnread() {
        val boot = reconcileSessionReadState(null, emptyList(), NOW, foreground = true).state
        val place = session("place", IDLE, 10.0, agent = HER_AGENT) {
            title = ""
            progress = progress.toBuilder().setTurnCount(1).build()
            herSource = HerSource.newBuilder().setChannel("telegram").setPlaceKind("group").setPlaceName("前端组").build()
        }
        val done = unreadSession("done", IDLE, 10.0, 1)
        assertTrue(place.isChannelPlace && !done.isChannelPlace)
        assertEquals("前端组", place.displayTitle)
        assertEquals("排查昨日报错日志", place.toBuilder().setTitle("排查昨日报错日志").build().displayTitle)
        assertEquals(setOf("done"), unreadCompletedSessionIds(listOf(place, done), boot))
    }

    @Test fun whatTheOwnerSawOnAnotherDeviceIsReadHere() {
        val base = SessionReadState(ms(NOW), mapOf("s1" to 1))
        fun unread(seen: Int): Set<String> {
            val s = unreadSession("s1", IDLE, 5.0, 3).toBuilder().setSeenTurns(seen).build()
            return unreadCompletedSessionIds(listOf(s), reconcileSessionReadState(base, listOf(s), at(5.0)).state)
        }
        assertEquals(setOf("s1"), unread(0))
        assertEquals(setOf("s1"), unread(2))
        assertTrue(unread(3).isEmpty())
    }

    @Test fun aTurnStoppedOnAQuestionItGoesOnFromIsNotFinished() {
        val s = unreadSession("s1", SessionStatus.SESSION_STATUS_WAITING_INPUT, turns = 2)
        assertEquals(2, s.finishedTurns)
        assertEquals(1, s.toBuilder().setActiveRunId("r2").build().finishedTurns)
    }

    @Test fun respectsForegroundViewingAndClearsOnReturn() {
        val base = SessionReadState(ms(NOW), mapOf("s1" to 1))
        val done = unreadSession("s1", IDLE, 5.0, 2)
        val bg = reconcileSessionReadState(base, listOf(done), at(5.0), viewedSessionId = "s1", foreground = false)
        assertFalse(bg.changed)
        assertEquals(setOf("s1"), unreadCompletedSessionIds(listOf(done), bg.state))
        val fg = reconcileSessionReadState(bg.state, listOf(done), at(6.0), viewedSessionId = "s1", foreground = true)
        assertTrue(fg.changed)
        assertEquals(2, fg.state.seenTurns["s1"])
        assertTrue(unreadCompletedSessionIds(listOf(done), fg.state).isEmpty())
    }

    @Test fun handlesOfflineCompletionOlderPagesAndNonCleanSettlement() {
        val base = SessionReadState(ms(NOW))
        val list = listOf(
            unreadSession("new_done", IDLE, 15.0, 1),
            unreadSession("ancient", IDLE, -3600.0, 4),
            unreadSession("stop", IDLE, 10.0, 1, failure = FailureKind.FAILURE_KIND_INTERRUPTED),
            unreadSession("fail", IDLE, 10.0, 1, failure = FailureKind.FAILURE_KIND_RATE_LIMIT),
            unreadSession("arch", ARCHIVED, 10.0, 1),
            unreadSession("zero", IDLE, 10.0, 0),
        )
        val r = reconcileSessionReadState(base, list, at(20.0), foreground = true)
        assertEquals(setOf("new_done"), unreadCompletedSessionIds(list, r.state))
        assertEquals(4, r.state.seenTurns["ancient"])
        assertEquals(1, r.state.seenTurns["stop"])
        assertEquals(1, r.state.seenTurns["fail"])
        assertEquals(1, r.state.seenTurns["arch"])
        assertTrue(unreadCompletedSessionIds(listOf(unreadSession("ancient", IDLE, 40.0, 4)), r.state).isEmpty())
    }

    @Test fun bubblesUpCollapsedHerTreeWithStrictPriority() {
        val base = SessionReadState(ms(NOW), mapOf("h" to 1))
        val parent = unreadSession("h", IDLE, 5.0, 1, agent = HER_AGENT)
        val runningChild = unreadSession("c1", RUNNING, 6.0, 0, parent = "h")
        val doneChild = unreadSession("c2", IDLE, 7.0, 1, parent = "h")
        val unreadActive = unreadCompletedSessionIds(listOf(parent, runningChild, doneChild), base)
        assertEquals(setOf("c2"), unreadActive)
        assertNull(treeMark(parent, listOf(runningChild, doneChild), unreadActive))

        val c1Done = unreadSession("c1", IDLE, 8.0, 1, parent = "h")
        val unreadSettled = unreadCompletedSessionIds(listOf(parent, c1Done, doneChild), base)
        assertEquals(TreeMark.Unread, treeMark(parent, listOf(c1Done, doneChild), unreadSettled))
        val failedChild = unreadSession("c3", CRASHED, 9.0, 1, parent = "h")
        assertEquals(TreeMark.Failed, treeMark(parent, listOf(doneChild, failedChild), unreadSettled))
        val waitingChild = unreadSession("c4", WAITING, 10.0, 1, parent = "h")
        assertEquals(TreeMark.Waiting, treeMark(parent, listOf(doneChild, failedChild, waitingChild), unreadSettled))
    }

    @Test fun readStatePersistsAsJson() {
        val s = SessionReadState(1.5e12, mapOf("a" to 3))
        val json = kotlinx.serialization.json.Json
        assertEquals(s, json.decodeFromString(SessionReadState.serializer(), json.encodeToString(SessionReadState.serializer(), s)))
    }
}

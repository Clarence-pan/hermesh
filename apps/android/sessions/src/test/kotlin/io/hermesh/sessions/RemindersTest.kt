package io.hermesh.sessions

import hermesh.local.v1.Local
import hermesh.machine.v1.Machine.MachineProblem
import hermesh.machine.v1.Machine.MachineProblemKind
import hermesh.machine.v1.Machine.MachineProblemKind.MACHINE_PROBLEM_KIND_DISK
import hermesh.machine.v1.Machine.MachineProblemKind.MACHINE_PROBLEM_KIND_FILES
import hermesh.machine.v1.Machine.MachineStatus
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// A port of RemindersTests.

private val now: Instant = Instant.ofEpochSecond(1_800_000_000)

private fun machine(id: String, vararg problems: MachineProblemKind, online: Boolean = true): Local.Machine =
    Local.Machine.newBuilder().setMachineId(id).setOnline(online)
        .setStatus(MachineStatus.newBuilder().addAllProblems(problems.map { MachineProblem.newBuilder().setKind(it).build() })).build()

class RemindersTest {
    @Test fun remindersComeInOrderOfUrgency() {
        val all = reminders(
            pairings = listOf("482913"),
            machines = listOf(machine("m1", MACHINE_PROBLEM_KIND_DISK, MACHINE_PROBLEM_KIND_FILES), machine("gone", MACHINE_PROBLEM_KIND_DISK, online = false)),
            shareRequests = listOf("o1"), pageAsks = listOf("v1"), shareInvites = listOf("o2"), expiring = listOf("g1" to now),
            guides = listOf(Reminder.Guide, Reminder.HerOff, Reminder.NotificationsOff, Reminder.SecondDevice), putOff = emptyMap(), demo = true,
        )
        // Nothing of a machine that is offline.
        assertEquals(
            listOf("demo", "pairing:482913", "problem:m1:2", "problem:m1:3", "share:o1", "page:v1", "invite:o2", "grant:g1:${now.epochSecond}", "guide", "her", "notifications", "device"),
            all.map { it.id },
        )
    }

    @Test fun aClosedReminderStaysAway() {
        fun left(putOff: Map<String, Instant>, until: Instant = now) = reminders(
            emptyList(), listOf(machine("m1", MACHINE_PROBLEM_KIND_DISK)), emptyList(), emptyList(), emptyList(), listOf("g1" to until), listOf(Reminder.HerOff), putOff,
        )
        assertEquals(3, left(emptyMap()).size)
        assertEquals(listOf<Reminder>(Reminder.Expiring("g1", now)), left(mapOf("problem:m1:2" to now, "her" to now)))
        val renewed = now.plusSeconds(30 * 86_400)
        assertTrue(Reminder.Expiring("g1", renewed) in left(mapOf("grant:g1:${now.epochSecond}" to now), renewed), "renewed, and near its end again")
    }

    @Test fun aSolvedProblemIsToldOfAgainWhenItReturns() {
        val closed = listOf("problem:m1:2", "problem:m2:2", "problem:m3:2", "problem:m4:2", "her").associateWith { now }
        val machines = listOf(
            machine("m1", MACHINE_PROBLEM_KIND_FILES), machine("m2", MACHINE_PROBLEM_KIND_DISK),
            machine("m3").toBuilder().clearStatus().build(), machine("m4", online = false),
        )
        val later = now.plusSeconds(86_400)
        assertEquals(closed, withoutSolved(closed, machines, later.minusSeconds(60)), "not within a day: it may come and go by the minute")
        assertEquals(setOf("problem:m2:2", "problem:m3:2", "problem:m4:2", "her"), withoutSolved(closed, machines, later).keys, "only the one known to be over")
    }
}

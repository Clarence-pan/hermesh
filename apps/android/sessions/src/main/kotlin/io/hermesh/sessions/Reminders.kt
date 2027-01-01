package io.hermesh.sessions

import hermesh.local.v1.Local
import hermesh.machine.v1.Machine.MachineProblemKind
import java.time.Instant

// The menu's reminders (docs/environments.md): what waits for the owner that no session's row shows, the most pressing
// first, then the guides. Each comes once: closed, it is found where it is dealt with. A port of
// HermeshSessions/Reminders.swift.

/** A thing the menu reminds the owner of, by what it is about. */
sealed class Reminder {
    /** What it is put off by. */
    abstract val id: String

    /** A request to connect, by its code. */
    data class Pairing(val code: String) : Reminder() {
        override val id get() = "pairing:$code"
    }

    /** A machine kept from working, by its id and what is wrong with it. */
    data class Problem(val machineId: String, val kind: MachineProblemKind) : Reminder() {
        override val id get() = "problem:$machineId:${kind.number}"
    }

    /** Someone asks to observe a session this device shared (docs/collaboration.md §3.1), by the offer's id. */
    data class ShareRequest(val offerId: String) : Reminder() {
        override val id get() = "share:$offerId"
    }

    /** Someone asks to see a session shared as a web page (docs/session-web-share.md), by their id on its list. */
    data class PageAsk(val viewerId: String) : Reminder() {
        override val id get() = "page:$viewerId"
    }

    /** An invite to observe someone's session, sent to this account's email address (§4.10), by the offer's id. */
    data class ShareInvite(val offerId: String) : Reminder() {
        override val id get() = "invite:$offerId"
    }

    /** A grant that ends within a week, by its id; renewed, it is told of again when that end comes near. */
    data class Expiring(val grantId: String, val until: Instant) : Reminder() {
        override val id get() = "grant:$grantId:${until.epochSecond}"
    }

    /** The sample workspace's task to try. */
    data object Demo : Reminder() {
        override val id get() = "demo"
    }

    /** The guide put off has a step left. */
    data object Guide : Reminder() {
        override val id get() = "guide"
    }

    /** Her runs nowhere yet. */
    data object HerOff : Reminder() {
        override val id get() = "her"
    }

    data object NotificationsOff : Reminder() {
        override val id get() = "notifications"
    }

    /** This phone is the only device that can approve. */
    data object SecondDevice : Reminder() {
        override val id get() = "device"
    }
}

/**
 * What to remind the owner of: the sample workspace's task, in it; requests to connect, machines kept from working
 * (while they are known to be), people who ask to see a session or invite this owner to one, grants that end soon, then
 * the guides. Without those closed (putOff: a reminder's id, and when it was closed).
 */
fun reminders(
    pairings: List<String>,
    machines: List<Local.Machine>,
    shareRequests: List<String>,
    pageAsks: List<String>,
    shareInvites: List<String>,
    expiring: List<Pair<String, Instant>>,
    guides: List<Reminder>,
    putOff: Map<String, Instant>,
    demo: Boolean = false,
): List<Reminder> {
    val problems = machines.filter { it.online || it.local }.flatMap { m -> m.status.problemsList.map { Reminder.Problem(m.machineId, it.kind) } }
    val all = listOfNotNull(Reminder.Demo.takeIf { demo }) + pairings.map { Reminder.Pairing(it) } + problems + shareRequests.map { Reminder.ShareRequest(it) } +
        pageAsks.map { Reminder.PageAsk(it) } + shareInvites.map { Reminder.ShareInvite(it) } + expiring.map { (id, until) -> Reminder.Expiring(id, until) } + guides
    return all.filter { it.id !in putOff }
}

/**
 * The closed reminders without the machines' problems that are over, which are told of again when they return. Not
 * within a day: a disk around the limit gains and loses its problem by the minute.
 */
fun withoutSolved(putOff: Map<String, Instant>, machines: List<Local.Machine>, now: Instant): Map<String, Instant> = putOff.filter { (id, closed) ->
    if (!id.startsWith("problem:") || now.epochSecond - closed.epochSecond < 86_400) return@filter true
    val m = machines.firstOrNull { id.startsWith("problem:${it.machineId}:") }
    if (m == null || !m.hasStatus() || !(m.online || m.local)) return@filter true
    m.status.problemsList.any { Reminder.Problem(m.machineId, it.kind).id == id }
}

import Foundation
import HermeshProto

// The menu's reminders (docs/environments.md): what waits for the owner that
// no session's row shows, the most pressing first, then the guides. Each
// comes once: closed, it is found where it is dealt with.

/// A thing the menu reminds the owner of, by what it is about.
public enum Reminder: Hashable, Identifiable, Sendable {
    /// A request to connect, by its code.
    case pairing(String)
    /// A machine kept from working, by its id and what is wrong with it.
    case problem(machine: String, kind: Hermesh_Machine_V1_MachineProblemKind)
    /// Someone asks to observe a session this device shared (docs/collaboration.md §3.1), by the offer's id.
    case shareRequest(String)
    /// Someone asks to see a session shared as a web page (docs/session-web-share.md), by their id on its list.
    case pageAsk(String)
    /// An invite to observe someone's session, sent to this account's email address (§4.10), by the offer's id.
    case shareInvite(String)
    /// A grant that ends within a week, by its id; renewed, it is told of again when that end comes near.
    case expiring(String, until: Date)
    /// The sample workspace's task to try.
    case demo
    /// The guide put off has a step left.
    case guide
    /// Her runs nowhere yet.
    case herOff
    case notificationsOff
    /// This device could stay quiet while a Mac is in use (docs/notifications-presence.md).
    case onlyInUse
    /// This phone is the only device that can approve.
    case secondDevice

    /// What it is put off by.
    public var id: String {
        switch self {
        case .pairing(let code): "pairing:" + code
        case .problem(let machine, let kind): "problem:\(machine):\(kind.rawValue)"
        case .shareRequest(let id): "share:" + id
        case .pageAsk(let id): "page:" + id
        case .shareInvite(let id): "invite:" + id
        case .expiring(let id, let until): "grant:\(id):\(Int(until.timeIntervalSince1970))"
        case .demo: "demo"
        case .guide: "guide"
        case .herOff: "her"
        case .notificationsOff: "notifications"
        case .onlyInUse: "only-in-use"
        case .secondDevice: "device"
        }
    }
}

/// What to remind the owner of: the sample workspace's task, in it; requests
/// to connect, machines kept from working (while they are known to be), people
/// who ask to see a session or invite this owner to one, grants that end soon,
/// then the guides. Without those closed (putOff: a reminder's id, and when it
/// was closed).
public func reminders(demo: Bool = false, pairings: [String], machines: [Hermesh_Local_V1_Machine], shareRequests: [String], pageAsks: [String], shareInvites: [String],
                      expiring: [(id: String, until: Date)], guides: [Reminder], putOff: [String: Date]) -> [Reminder] {
    let problems = machines.filter { $0.online || $0.local }.flatMap { m in m.status.problems.map { Reminder.problem(machine: m.machineID, kind: $0.kind) } }
    let all = (demo ? [Reminder.demo] : []) + pairings.map(Reminder.pairing) + problems + shareRequests.map(Reminder.shareRequest) + pageAsks.map(Reminder.pageAsk)
        + shareInvites.map(Reminder.shareInvite) + expiring.map { Reminder.expiring($0.id, until: $0.until) } + guides
    return all.filter { putOff[$0.id] == nil }
}

/// The closed reminders without the machines' problems that are over, which
/// are told of again when they return. Not within a day: a disk around the
/// limit gains and loses its problem by the minute.
public func withoutSolved(_ putOff: [String: Date], machines: [Hermesh_Local_V1_Machine], now: Date) -> [String: Date] {
    putOff.filter { id, closed in
        guard id.hasPrefix("problem:"), now.timeIntervalSince(closed) >= 86400,
              let m = machines.first(where: { id.hasPrefix("problem:\($0.machineID):") }), m.hasStatus, m.online || m.local else { return true }
        return m.status.problems.contains { Reminder.problem(machine: m.machineID, kind: $0.kind).id == id }
    }
}

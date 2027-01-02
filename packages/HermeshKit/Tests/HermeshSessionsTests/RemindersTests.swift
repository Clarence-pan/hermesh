import Foundation
import HermeshProto
import Testing
@testable import HermeshSessions

private func machine(_ id: String, online: Bool = true, _ problems: Hermesh_Machine_V1_MachineProblemKind...) -> Hermesh_Local_V1_Machine {
    .with {
        $0.machineID = id
        $0.online = online
        $0.status.problems = problems.map { kind in .with { $0.kind = kind } }
    }
}

@Test func remindersComeInOrderOfUrgency() {
    let all = reminders(pairings: ["482913"], machines: [machine("m1", .disk, .files), machine("gone", online: false, .disk)], shareRequests: ["o1"],
                        pageAsks: ["v1"], shareInvites: ["o2"], expiring: [("g1", now)],
                        guides: [.guide, .herOff, .notificationsOff, .onlyInUse, .secondDevice], putOff: [:])
    #expect(all.map(\.id) == ["pairing:482913", "problem:m1:2", "problem:m1:3", "share:o1", "page:v1", "invite:o2", "grant:g1:\(Int(now.timeIntervalSince1970))",
                              "guide", "her", "notifications", "only-in-use", "device"], "nothing of a machine that is offline")
}

@Test func aClosedReminderStaysAway() {
    func left(_ putOff: [String: Date], until: Date = now) -> [Reminder] {
        reminders(pairings: [], machines: [machine("m1", .disk)], shareRequests: [], pageAsks: [], shareInvites: [], expiring: [("g1", until)],
                  guides: [.herOff], putOff: putOff)
    }
    #expect(left([:]).count == 3)
    #expect(left(["problem:m1:2": now, "her": now]) == [.expiring("g1", until: now)])
    let renewed = now.addingTimeInterval(30 * 86400)
    #expect(left(["grant:g1:\(Int(now.timeIntervalSince1970))": now], until: renewed).contains(.expiring("g1", until: renewed)), "renewed, and near its end again")
}

@Test func aSolvedProblemIsToldOfAgainWhenItReturns() {
    let closed = ["problem:m1:2": now, "problem:m2:2": now, "problem:m3:2": now, "problem:m4:2": now, "her": now]
    var unknown = machine("m3")
    unknown.clearStatus()
    let machines = [machine("m1", .files), machine("m2", .disk), unknown, machine("m4", online: false)]
    let later = now.addingTimeInterval(86400)
    #expect(withoutSolved(closed, machines: machines, now: later.addingTimeInterval(-60)) == closed, "not within a day: it may come and go by the minute")
    #expect(Set(withoutSolved(closed, machines: machines, now: later).keys) == ["problem:m2:2", "problem:m3:2", "problem:m4:2", "her"],
            "only the one known to be over")
}

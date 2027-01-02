import HermeshProto
import SwiftUI

// What keeps an environment from working (MachineStatus.problems), in words the owner acts on: what is wrong, what it
// breaks, how it recovers. The Mac's (health.tsx), on every screen that shows an environment: the menu's reminders, the
// account menu, its card and its page.

extension Hermesh_Machine_V1_MachineProblem {
    /// Out of processes altogether: nothing starts; the rest only warns.
    var severe: Bool { kind == .processes && used >= limit }

    func title(on machine: String) -> String {
        switch kind {
        case .processes: severe ? String(localized: "\(machine) can’t start new programs") : String(localized: "\(machine) is running out of processes")
        case .disk: String(localized: "\(machine)’s disk is nearly full")
        case .files: String(localized: "Hermesh on \(machine) is running out of open files")
        case .dataMove: String(localized: "Some earlier data on \(machine) wasn’t moved")
        default: String(localized: "Can’t read the PATH of \(machine)’s Terminal")
        }
    }

    var body: String {
        let used = "\(used)", limit = "\(limit)", count = "\(culpritCount)"
        switch kind {
        case .processes where severe && culprit.isEmpty:
            return String(localized: "Process limit reached (\(used) / \(limit)). Hermesh can’t start agent providers, so new tasks will fail. It will recover automatically once the program holding those processes quits.")
        case .processes where severe:
            return String(localized: "Process limit reached (\(used) / \(limit)), including \(count) finished processes that \(culprit) never cleaned up. Hermesh can’t start agent providers, so new tasks will fail. Quit \(culprit) to recover automatically.")
        case .processes where culprit.isEmpty:
            return String(localized: "Processes are near the system limit (\(used) / \(limit)). Once reached, Hermesh won’t be able to start agent providers.")
        case .processes:
            return String(localized: "Processes are near the system limit (\(used) / \(limit)), including \(count) finished processes that \(culprit) never cleaned up. Quit \(culprit) before Hermesh can no longer start agent providers.")
        case .disk:
            return String(localized: "Only \(byteText(self.used)) remaining. When the disk is full, new tasks can’t create a worktree or save task records.")
        case .files:
            return String(localized: "\(used) of \(limit) open files in use. Restarting Hermesh helps; if this keeps happening, copy the diagnostics and send them to us.")
        case .dataMove:
            return String(localized: "Some tasks from before the update don’t show yet: \(detail). The earlier data is untouched; Hermesh tries again the next time it starts.")
        default:
            return String(localized: "\(detail). Agent providers installed via nvm, npm, or similar tools may not be found. Check whether a new Terminal window opens slowly or waits for input. Hermesh retries every minute.")
        }
    }

    /// A few words, beside its name.
    var short: String {
        switch kind {
        case .processes: severe ? String(localized: "Can’t start programs") : String(localized: "Running out of processes")
        case .disk: String(localized: "Disk nearly full")
        case .files: String(localized: "Running out of files")
        case .dataMove: String(localized: "Data not moved")
        default: String(localized: "Can’t read PATH")
        }
    }
}

/// An environment's problems at the top of its page.
struct MachineProblems: View {
    let machine: Machine

    var body: some View {
        if machine.online, !machine.status.problems.isEmpty {
            Section {
                ForEach(machine.status.problems, id: \.kind) { p in
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(p.title(on: machine.machineName))
                            Text(p.body).font(.subheadline).foregroundStyle(.secondary)
                        }
                    } icon: {
                        Image(systemName: "exclamationmark.triangle").foregroundStyle(p.severe ? .red : .orange)
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityIdentifier("env-problem")
                }
            }
        }
    }
}

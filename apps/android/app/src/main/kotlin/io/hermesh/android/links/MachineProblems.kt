package io.hermesh.android.links

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import hermesh.local.v1.Local
import hermesh.machine.v1.Machine.MachineProblem
import hermesh.machine.v1.Machine.MachineProblemKind
import io.hermesh.android.ui.ListRow
import io.hermesh.android.ui.Sym
import io.hermesh.android.ui.T
import io.hermesh.android.ui.Type
import io.hermesh.android.ui.colors
import io.hermesh.android.ui.section
import io.hermesh.android.ui.separatorInset
import io.hermesh.kit.L

// What keeps an environment from working (MachineStatus.problems), in words the owner acts on: what is wrong, what it
// breaks, how it recovers (MachineProblems.swift). The Mac's (health.tsx), on every screen that shows an environment:
// the menu's reminders, the account menu, its card and its page.

/** Out of processes altogether: nothing starts; the rest only warns. */
val MachineProblem.severe: Boolean get() = kind == MachineProblemKind.MACHINE_PROBLEM_KIND_PROCESSES && used >= limit

fun MachineProblem.title(machine: String): String = when (kind) {
    MachineProblemKind.MACHINE_PROBLEM_KIND_PROCESSES -> if (severe) L("%@ can’t start new programs", machine) else L("%@ is running out of processes", machine)
    MachineProblemKind.MACHINE_PROBLEM_KIND_DISK -> L("%@’s disk is nearly full", machine)
    MachineProblemKind.MACHINE_PROBLEM_KIND_FILES -> L("Hermesh on %@ is running out of open files", machine)
    MachineProblemKind.MACHINE_PROBLEM_KIND_DATA_MOVE -> L("Some earlier data on %@ wasn’t moved", machine)
    else -> L("Can’t read the PATH of %@’s Terminal", machine)
}

val MachineProblem.body: String
    get() = when (kind) {
        MachineProblemKind.MACHINE_PROBLEM_KIND_PROCESSES -> when {
            severe && culprit.isEmpty() -> L("Process limit reached (%@ / %@). Hermesh can’t start agent providers, so new tasks will fail. It will recover automatically once the program holding those processes quits.", "$used", "$limit")
            severe -> L("Process limit reached (%@ / %@), including %@ finished processes that %@ never cleaned up. Hermesh can’t start agent providers, so new tasks will fail. Quit %@ to recover automatically.", "$used", "$limit", "$culpritCount", culprit, culprit)
            culprit.isEmpty() -> L("Processes are near the system limit (%@ / %@). Once reached, Hermesh won’t be able to start agent providers.", "$used", "$limit")
            else -> L("Processes are near the system limit (%@ / %@), including %@ finished processes that %@ never cleaned up. Quit %@ before Hermesh can no longer start agent providers.", "$used", "$limit", "$culpritCount", culprit, culprit)
        }
        MachineProblemKind.MACHINE_PROBLEM_KIND_DISK -> L("Only %@ remaining. When the disk is full, new tasks can’t create a worktree or save task records.", byteText(used))
        MachineProblemKind.MACHINE_PROBLEM_KIND_FILES -> L("%@ of %@ open files in use. Restarting Hermesh helps; if this keeps happening, copy the diagnostics and send them to us.", "$used", "$limit")
        MachineProblemKind.MACHINE_PROBLEM_KIND_DATA_MOVE -> L("Some tasks from before the update don’t show yet: %@. The earlier data is untouched; Hermesh tries again the next time it starts.", detail)
        else -> L("%@. Agent providers installed via nvm, npm, or similar tools may not be found. Check whether a new Terminal window opens slowly or waits for input. Hermesh retries every minute.", detail)
    }

/** A few words, beside its name. */
val MachineProblem.short: String
    get() = when (kind) {
        MachineProblemKind.MACHINE_PROBLEM_KIND_PROCESSES -> if (severe) L("Can’t start programs") else L("Running out of processes")
        MachineProblemKind.MACHINE_PROBLEM_KIND_DISK -> L("Disk nearly full")
        MachineProblemKind.MACHINE_PROBLEM_KIND_FILES -> L("Running out of files")
        MachineProblemKind.MACHINE_PROBLEM_KIND_DATA_MOVE -> L("Data not moved")
        else -> L("Can’t read PATH")
    }

/** An environment's problems at the top of its page. */
fun LazyListScope.machineProblems(m: Local.Machine) {
    if (!m.online || m.status.problemsCount == 0) return
    section("problems") {
        for (p in m.status.problemsList) {
            ListRow(Modifier.separatorInset(53.dp).semantics(mergeDescendants = true) {}, id = "env-problem") {
                Sym("exclamationmark.triangle", 21.dp, color = if (p.severe) colors.red else colors.orange)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    T(p.title(m.machineName), style = Type.body)
                    T(p.body, style = Type.subheadline, color = colors.secondaryLabel)
                }
            }
        }
    }
}

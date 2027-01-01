import type { Machine } from "@hermesh/proto/local";
import { MachineProblemKind, type MachineProblem } from "@hermesh/proto/machine";
import { formatBytes } from "@hermesh/core";
import { i18n } from "../../shared/i18n";
import { Icon } from "./icons";

// What keeps a machine from working (MachineStatus.problems), in words the
// person acts on: what is wrong, what it breaks, how it recovers. The same
// for this Mac and for the owner's other machines, on every screen that
// shows a machine: the sidebar's reminders, its node on the map and its card,
// its page in settings.

export const problemsOf = (m: Machine): MachineProblem[] => m.status?.problems ?? [];

/** Out of processes altogether: nothing starts; the rest only warns. */
export const severe = (p: MachineProblem) => p.kind === MachineProblemKind.PROCESSES && p.used >= p.limit;

/** The machine as the text names it: this Mac, or its name. */
export const machineLabel = (m: Machine) => (m.local ? i18n.t("common:health.thisMac") : m.machineName);

export function problemTitle(m: Machine, p: MachineProblem): string {
  const name = machineLabel(m);
  switch (p.kind) {
    case MachineProblemKind.PROCESSES:
      return i18n.t(severe(p) ? "common:health.processesTitle" : "common:health.processesTitleNear", { name });
    case MachineProblemKind.DISK:
      return i18n.t("common:health.diskTitle", { name });
    case MachineProblemKind.FILES:
      return i18n.t("common:health.filesTitle", { name });
    case MachineProblemKind.DATA_MOVE:
      return i18n.t("common:health.dataMoveTitle", { name });
    default:
      return i18n.t("common:health.shellPathTitle", { name });
  }
}

/** What is left on its disk, as its own system counts it: the same number as on its card. */
export const diskFree = (m: Machine, p: MachineProblem) => formatBytes(p.used, m.status?.platform ?? "");

export function problemBody(m: Machine, p: MachineProblem): string {
  const n = { used: String(p.used), limit: String(p.limit), culprit: p.culprit, count: p.culpritCount };
  switch (p.kind) {
    case MachineProblemKind.PROCESSES:
      if (severe(p)) return i18n.t(p.culprit ? "common:health.processesBodyCulprit" : "common:health.processesBody", n);
      return i18n.t(p.culprit ? "common:health.processesBodyNearCulprit" : "common:health.processesBodyNear", n);
    case MachineProblemKind.DISK:
      return i18n.t("common:health.diskBody", { free: diskFree(m, p) });
    case MachineProblemKind.FILES:
      return i18n.t("common:health.filesBody", n);
    case MachineProblemKind.DATA_MOVE:
      return i18n.t("common:health.dataMoveBody", { detail: p.detail });
    default:
      return i18n.t("common:health.shellPathBody", { detail: p.detail });
  }
}

/** A few words for the machine's node on the map. */
export function problemShort(p: MachineProblem): string {
  switch (p.kind) {
    case MachineProblemKind.PROCESSES:
      return i18n.t(severe(p) ? "common:health.shortProcesses" : "common:health.shortProcessesNear");
    case MachineProblemKind.DISK:
      return i18n.t("common:health.shortDisk");
    case MachineProblemKind.FILES:
      return i18n.t("common:health.shortFiles");
    case MachineProblemKind.DATA_MOVE:
      return i18n.t("common:health.shortDataMove");
    default:
      return i18n.t("common:health.shortShellPath");
  }
}

/** On this Mac, out of processes: Activity Monitor shows what holds them. */
const opensActivityMonitor = (m: Machine, p: MachineProblem) => m.local && p.kind === MachineProblemKind.PROCESSES;

/** A machine's problems at the top of its page in settings. */
export function Problems({ m }: { m: Machine }) {
  const ps = problemsOf(m);
  if (ps.length === 0) return null;
  return (
    <div className="health-list" role="list" aria-label={i18n.t("common:health.listLabel")}>
      {ps.map((p) => (
        <div key={p.kind} className={`health ${severe(p) ? "bad" : "warn"}`} role="listitem">
          <Icon name="warn" />
          <div>
            <b>{problemTitle(m, p)}</b>
            <p>{problemBody(m, p)}</p>
            {opensActivityMonitor(m, p) && (
              <div className="health-acts">
                <button className="btn sm" onClick={() => window.hermesh?.openActivityMonitor()}>{i18n.t("common:health.openActivityMonitor")}</button>
              </div>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}

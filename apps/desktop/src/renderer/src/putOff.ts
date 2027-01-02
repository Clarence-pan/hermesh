import type { Machine } from "@hermesh/proto/local";
import type { MachineProblem } from "@hermesh/proto/machine";

/** The sidebar's reminders the owner closed (Reminders.tsx), by key, with when: each comes once. */
export type PutOff = Record<string, number>;

const DAY = 86_400_000;

export function parsePutOff(raw: unknown): PutOff {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  return Object.fromEntries(Object.entries(raw).filter((e): e is [string, number] => typeof e[1] === "number"));
}

/** Whether a reminder was closed; one that comes back `daily`, within a day. */
export const isPutOff = (off: PutOff, key: string, now: number, daily = false) => off[key] !== undefined && (!daily || now - off[key] < DAY);

export const problemKey = (m: Pick<Machine, "machineId">, p: Pick<MachineProblem, "kind">) => `problem:${m.machineId}:${p.kind}`;

/**
 * The closed reminders without the machines' problems that are over, which are told of again when they return; the
 * same object when there is none. Not within a day: a disk around the limit gains and loses its problem by the minute.
 */
export function withoutSolved(off: PutOff, machines: Pick<Machine, "machineId" | "local" | "online" | "status">[], now: number): PutOff {
  const over = Object.keys(off).filter((key) => {
    if (!key.startsWith("problem:") || now - off[key] < DAY) return false;
    const m = machines.find((x) => key.startsWith(`problem:${x.machineId}:`));
    return !!m?.status && (m.local || m.online) && !m.status.problems.some((p) => problemKey(m, p) === key);
  });
  return over.length ? Object.fromEntries(Object.entries(off).filter(([key]) => !over.includes(key))) : off;
}

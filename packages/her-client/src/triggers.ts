import type { TriggerSummary } from "@hermesh/her-protocol";

// 触发任务面板用的纯逻辑：间隔文案、列表分组、状态点。与定时任务分开。

export const TRIGGER_INTERVAL_PRESETS = [30, 60, 300, 900, 3600] as const;
export const TRIGGER_MIN_INTERVAL = 5;
export const TRIGGER_MAX_INTERVAL = 86_400;
export const TRIGGER_MAX_RETRIES = 10;

/** 把秒数收成 `30s` / `5m` / `1h`，和 her 的 when 字段同一套。 */
export function intervalText(secs: number): string {
  if (secs % 3600 === 0) return `${secs / 3600}h`;
  if (secs % 60 === 0) return `${secs / 60}m`;
  return `${secs}s`;
}

/** 读间隔：纯数字当秒，或 `30s` / `5m` / `1h`。 */
export function parseInterval(text: string): number | null {
  const raw = text.trim().toLowerCase();
  const m = /^(\d+)\s*(s|sec|secs|second|seconds|m|min|mins|minute|minutes|h|hr|hrs|hour|hours)?$/.exec(raw);
  if (!m) return null;
  const n = Number(m[1]);
  const unit = m[2] ?? "";
  const secs = unit.startsWith("h") ? n * 3600 : unit.startsWith("m") ? n * 60 : n;
  if (secs < TRIGGER_MIN_INTERVAL || secs > TRIGGER_MAX_INTERVAL) return null;
  return secs;
}

export function triggerGroups(triggers: TriggerSummary[]): { active: TriggerSummary[]; paused: TriggerSummary[] } {
  return {
    active: triggers.filter((t) => t.state === "active"),
    paused: triggers.filter((t) => t.state === "paused"),
  };
}

/** 状态点：未看过的失败优先，其次正在跑。 */
export function triggerDot(triggers: TriggerSummary[] | null | undefined): "failed" | "running" | null {
  if (triggers?.some((t) => !t.running && t.last_run?.outcome === "failed")) return "failed";
  if (triggers?.some((t) => t.running)) return "running";
  return null;
}

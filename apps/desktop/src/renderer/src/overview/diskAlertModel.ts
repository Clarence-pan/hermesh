import type { DiskSpaceStatus } from "@hermesh/proto/machine";
import type { Machine } from "@hermesh/proto/local";

// 与 proto DiskSpaceSeverity 数值一致；桌面 node --test 不能加载 TS enum。
const SEVERITY_WARNING = 2;
const SEVERITY_CRITICAL = 3;

export type DiskAlertLevel = "warning" | "critical";

export interface DiskAlert {
  machineId: string;
  name: string;
  local: boolean;
  level: DiskAlertLevel;
  status: DiskSpaceStatus;
}

/** 从各环境状态里挑出需要横幅的磁盘告警，严重的在前。 */
export function diskAlertsOf(machines: Machine[]): DiskAlert[] {
  const out: DiskAlert[] = [];
  for (const m of machines) {
    const d = m.status?.diskSpace;
    if (!d) continue;
    const level = levelOf(d.severity);
    if (!level) continue;
    out.push({
      machineId: m.machineId,
      name: m.machineName,
      local: m.local,
      level,
      status: d,
    });
  }
  out.sort((a, b) => (a.level === b.level ? 0 : a.level === "critical" ? -1 : 1));
  return out;
}

export function levelOf(severity: number): DiskAlertLevel | null {
  if (severity === SEVERITY_CRITICAL) return "critical";
  if (severity === SEVERITY_WARNING) return "warning";
  return null;
}

export function formatDiskGb(bytes: bigint | number): string {
  const n = typeof bytes === "bigint" ? Number(bytes) : bytes;
  return `${(n / 2 ** 30).toFixed(1)} GB`;
}

export function formatDiskPct(pct: number): string {
  return `${pct.toFixed(1)}%`;
}

/** 横幅的静态 HTML，给渲染测试核对警告/临界样式和文案。 */
export function diskAlertMarkup(alert: DiskAlert, text: { title: string; body: string }): string {
  return `<div class="ov-disk ${alert.level}" role="alert" data-testid="disk-alert-${alert.level}"><b>${text.title}</b><p>${text.body}</p></div>`;
}

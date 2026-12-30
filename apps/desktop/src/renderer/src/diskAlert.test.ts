import assert from "node:assert/strict";
import test from "node:test";
import type { Machine } from "@hermesh/proto/local";
import { diskAlertMarkup, diskAlertsOf, formatDiskGb } from "./overview/diskAlertModel.ts";

const SEVERITY_OK = 1;
const SEVERITY_WARNING = 2;
const SEVERITY_CRITICAL = 3;

const machine = (severity: number, free: bigint, blocked: boolean): Machine =>
  ({
    machineId: "m1",
    machineName: "mac-mini",
    local: true,
    status: {
      diskSpace: {
        severity,
        freeBytes: free,
        totalBytes: 100n * 1024n * 1024n * 1024n,
        freePercent: Number(free) / (100 * 2 ** 30) * 100,
        path: "/data",
        mount: "/",
        worktreeBlocked: blocked,
        thresholds: {
          intervalSeconds: 30,
          warningBytes: 5n * 1024n * 1024n * 1024n,
          warningPercent: 5,
          criticalBytes: 3n * 1024n * 1024n * 1024n,
          criticalPercent: 3,
        },
      },
    },
  }) as unknown as Machine;

test("diskAlertsOf keeps warning and critical machines", () => {
  const warn = diskAlertsOf([machine(SEVERITY_WARNING, 4509715660n, false)]);
  assert.equal(warn.length, 1);
  assert.equal(warn[0].level, "warning");
  const crit = diskAlertsOf([machine(SEVERITY_CRITICAL, 2254857830n, true)]);
  assert.equal(crit[0].level, "critical");
  assert.equal(diskAlertsOf([machine(SEVERITY_OK, 50n * 1024n ** 3n, false)]).length, 0);
});

test("warning banner markup names remaining space", () => {
  const html = diskAlertMarkup(diskAlertsOf([machine(SEVERITY_WARNING, 4509715660n, false)])[0], {
    title: "mac-mini is low on disk space: 4.2 GB (4.2%) left",
    body: "Warning threshold is 5.0 GB or 5.0%. Clean up old worktrees or free space on /.",
  });
  assert.match(html, /disk-alert-warning/);
  assert.match(html, /4\.2 GB/);
  assert.match(html, /ov-disk warning/);
});

test("critical banner markup says worktree creation is blocked", () => {
  const html = diskAlertMarkup(diskAlertsOf([machine(SEVERITY_CRITICAL, 2254857830n, true)])[0], {
    title: "mac-mini is critically low on disk space: 2.1 GB (2.1%) left",
    body: "New worktree creation is blocked until space is freed on /.",
  });
  assert.match(html, /disk-alert-critical/);
  assert.match(html, /2\.1 GB/);
  assert.match(html, /blocked/);
  assert.match(html, /ov-disk critical/);
});

test("formatDiskGb uses one decimal", () => {
  assert.equal(formatDiskGb(4509715660n), "4.2 GB");
});

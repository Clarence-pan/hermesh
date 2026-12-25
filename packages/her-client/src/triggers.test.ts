import assert from "node:assert/strict";
import { test } from "node:test";
import type { TriggerSummary } from "@hermesh/her-protocol";
import { intervalText, parseInterval, triggerDot, triggerGroups } from "./triggers.ts";

const trigger = (over: Partial<TriggerSummary> = {}): TriggerSummary => ({
  id: "t_1",
  name: "磁盘",
  when: "every 30s · edge",
  state: "active",
  ...over,
});

test("interval text and parse cover seconds, minutes and hours", () => {
  assert.equal(intervalText(30), "30s");
  assert.equal(intervalText(60), "1m");
  assert.equal(intervalText(300), "5m");
  assert.equal(intervalText(3600), "1h");
  assert.equal(parseInterval("30"), 30);
  assert.equal(parseInterval("30s"), 30);
  assert.equal(parseInterval("5m"), 300);
  assert.equal(parseInterval("1h"), 3600);
  assert.equal(parseInterval("4s"), null);
  assert.equal(parseInterval("soon"), null);
});

test("the trigger list keeps active before paused", () => {
  const all = [trigger({ id: "a", state: "paused" }), trigger({ id: "b" }), trigger({ id: "c" })];
  const { active, paused } = triggerGroups(all);
  assert.deepEqual(
    [active.map((t) => t.id), paused.map((t) => t.id)],
    [
      ["b", "c"],
      ["a"],
    ],
  );
});

test("the triggers dot: failure first, then running", () => {
  assert.equal(triggerDot(undefined), null);
  assert.equal(triggerDot([trigger()]), null);
  assert.equal(triggerDot([trigger({ running: true })]), "running");
  assert.equal(triggerDot([trigger({ last_run: { started: "2026-11-05T01:00:00Z", outcome: "failed" } })]), "failed");
});

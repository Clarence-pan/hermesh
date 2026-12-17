import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { SessionSchema, SessionStatus } from "@hermesh/proto/session";
import { describe, expect, test } from "vitest";
import {
  filterSessionsByTime,
  lastActivityDate,
  parseSessionTimeFilter,
  sessionInTimeFilter,
  sessionTimeCutoff,
  timeFilterHidesAll,
} from "./sessionTime";
import { session } from "./testing";

/** 2026-10-19 15:42:30.500 本地时间。 */
const now = new Date(2026, 9, 19, 15, 42, 30, 500);

describe("session time filter", () => {
  test("cutoff is local midnight; N days includes today and the previous N-1 calendar days", () => {
    expect(sessionTimeCutoff("all", now)).toBeNull();
    expect(sessionTimeCutoff("today", now)).toEqual(new Date(2026, 9, 19, 0, 0, 0, 0));
    expect(sessionTimeCutoff("3d", now)).toEqual(new Date(2026, 9, 17, 0, 0, 0, 0));
    expect(sessionTimeCutoff("7d", now)).toEqual(new Date(2026, 9, 13, 0, 0, 0, 0));
    // 10 月 19 日往前 29 天是 9 月 20 日 0 点。
    expect(sessionTimeCutoff("30d", now)).toEqual(new Date(2026, 8, 20, 0, 0, 0, 0));
    // 跨年：1 月 2 日的「最近 3 天」从去年 12 月 31 日 0 点起。
    const year = new Date(2026, 0, 2, 8, 0, 0);
    expect(sessionTimeCutoff("3d", year)).toEqual(new Date(2025, 11, 31, 0, 0, 0, 0));
  });

  test("the cutoff instant is included and the millisecond before is not", () => {
    const start = new Date(2026, 9, 19, 0, 0, 0, 0);
    const on = create(SessionSchema, { sessionId: "on", status: SessionStatus.IDLE, updatedAt: timestampFromDate(start) });
    const before = create(SessionSchema, {
      sessionId: "before",
      status: SessionStatus.IDLE,
      updatedAt: timestampFromDate(new Date(start.getTime() - 1)),
    });
    expect(sessionInTimeFilter(on, "today", now)).toBe(true);
    expect(sessionInTimeFilter(before, "today", now)).toBe(false);
    expect(sessionInTimeFilter(before, "3d", now)).toBe(true);
  });

  test("updatedAt wins, createdAt is the fallback, and a session with neither stays out of a bounded window", () => {
    const updatedOld = session("old", SessionStatus.IDLE, { updated: -3 * 86400, created: -60 });
    expect(lastActivityDate(updatedOld)?.getTime()).toBe(new Date(2026, 9, 19, 15, 42).getTime() - 3 * 86400 * 1000);
    // 创建于一小时前，但最后活动在 3 天前：按活动时间，不在「今天」。
    expect(sessionInTimeFilter(updatedOld, "today", now)).toBe(false);
    expect(sessionInTimeFilter(updatedOld, "7d", now)).toBe(true);

    const createdOnly = create(SessionSchema, {
      sessionId: "created",
      status: SessionStatus.IDLE,
      createdAt: timestampFromDate(new Date(2026, 9, 19, 1, 0, 0)),
    });
    expect(lastActivityDate(createdOnly)?.getHours()).toBe(1);
    expect(sessionInTimeFilter(createdOnly, "today", now)).toBe(true);

    const neither = create(SessionSchema, { sessionId: "none", status: SessionStatus.IDLE });
    expect(lastActivityDate(neither)).toBeUndefined();
    expect(sessionInTimeFilter(neither, "today", now)).toBe(false);
    expect(sessionInTimeFilter(neither, "all", now)).toBe(true);
  });

  test("pinned sessions use the same window, and All keeps every session", () => {
    const pinned = session("pin", SessionStatus.IDLE, { updated: -40 * 86400 });
    pinned.pinned = true;
    const fresh = session("fresh", SessionStatus.IDLE, { updated: -60 });
    expect(sessionInTimeFilter(pinned, "30d", now)).toBe(false);
    expect(filterSessionsByTime([pinned, fresh], "today", now).map((s) => s.sessionId)).toEqual(["fresh"]);
    expect(filterSessionsByTime([pinned, fresh], "all", now).map((s) => s.sessionId)).toEqual(["pin", "fresh"]);
  });

  test("unknown stored values fall back to all, and the empty-state flag ignores archived sessions unless they are shown", () => {
    expect(parseSessionTimeFilter(undefined)).toBe("all");
    expect(parseSessionTimeFilter("nope")).toBe("all");
    expect(parseSessionTimeFilter("7d")).toBe("7d");
    const old = session("old", SessionStatus.IDLE, { updated: -10 * 86400 });
    const archived = session("arch", SessionStatus.ARCHIVED, { updated: -10 * 86400 });
    const today = session("today", SessionStatus.IDLE, { updated: -60 });
    expect(timeFilterHidesAll([old], "today", now, false)).toBe(true);
    expect(timeFilterHidesAll([today], "today", now, false)).toBe(false);
    expect(timeFilterHidesAll([archived], "today", now, false)).toBe(false);
    expect(timeFilterHidesAll([archived], "today", now, true)).toBe(true);
    expect(timeFilterHidesAll([], "today", now, false)).toBe(false);
    expect(timeFilterHidesAll([old], "all", now, false)).toBe(false);
  });
});

import { SessionStatus, type Session } from "@hermesh/proto/session";
import { dateOf } from "./sessions";

// 会话列表的时间筛选。三端各有一份拷贝（HermeshKit、Android sessions），改这里要一起改。
//
// 边界按本地日历午夜，和 WorkPeriod.firstDay / withinWeek 同一套：
// 「今天」= 本地今天 0 点起；「最近 N 天」= 本地今天再往前 N−1 个日历日的 0 点起（含今天）。
// 不是滚动的 N×24 小时。活动时间取 updatedAt，没有则用 createdAt；两个都没有的会话只出现在「全部」。

/** 列表时间筛选项。默认 all。 */
export const sessionTimeFilters = ["all", "today", "3d", "7d", "30d"] as const;
export type SessionTimeFilter = (typeof sessionTimeFilters)[number];

const daysOf: Record<SessionTimeFilter, number | null> = {
  all: null,
  today: 1,
  "3d": 3,
  "7d": 7,
  "30d": 30,
};

/** 窗口含今天在内的日历天数；all 没有截止。 */
export function sessionTimeWindowDays(filter: SessionTimeFilter): number | null {
  return daysOf[filter];
}

/** 非法或缺失的存档值回到「全部」。 */
export function parseSessionTimeFilter(raw: unknown): SessionTimeFilter {
  return typeof raw === "string" && (sessionTimeFilters as readonly string[]).includes(raw) ? (raw as SessionTimeFilter) : "all";
}

function startOfLocalDay(d: Date): Date {
  const out = new Date(d);
  out.setHours(0, 0, 0, 0);
  return out;
}

/**
 * 窗口起点（本地午夜，含该时刻）。all 返回 null。
 * 最近 N 天从今天往前数 N−1 天的 0 点开始。
 */
export function sessionTimeCutoff(filter: SessionTimeFilter, now: Date): Date | null {
  const days = daysOf[filter];
  if (days == null) return null;
  const start = startOfLocalDay(now);
  start.setDate(start.getDate() - (days - 1));
  return start;
}

/** 最后活动时间：updatedAt 优先，否则 createdAt。都没有则 undefined。 */
export function lastActivityDate(s: Session): Date | undefined {
  return dateOf(s.updatedAt) ?? dateOf(s.createdAt);
}

/** 置顶和当前打开的会话不豁免，和其它会话用同一条边界。 */
export function sessionInTimeFilter(s: Session, filter: SessionTimeFilter, now: Date): boolean {
  const cutoff = sessionTimeCutoff(filter, now);
  if (!cutoff) return true;
  const at = lastActivityDate(s);
  return at !== undefined && at.getTime() >= cutoff.getTime();
}

export function filterSessionsByTime(sessions: readonly Session[], filter: SessionTimeFilter, now: Date): Session[] {
  if (filter === "all") return [...sessions];
  return sessions.filter((s) => sessionInTimeFilter(s, filter, now));
}

/**
 * 筛选把本来能显示的会话都藏起来了（归档且未打开「显示归档」的不算）。
 * 用来切换空状态，而不是显示「还没有任务」。
 */
export function timeFilterHidesAll(sessions: readonly Session[], filter: SessionTimeFilter, now: Date, showArchived: boolean): boolean {
  if (filter === "all") return false;
  let any = false;
  for (const s of sessions) {
    if (!showArchived && s.status === SessionStatus.ARCHIVED) continue;
    any = true;
    if (sessionInTimeFilter(s, filter, now)) return false;
  }
  return any;
}

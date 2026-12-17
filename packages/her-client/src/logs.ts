// Her 日志页的投影，和对话的 reducer 分开：思考、工具参数和进度原样留下
// （不打码），只把 text_delta 丢掉。桌面用这份；iOS / Android 各有一份相同规则的拷贝。

import type {
  ActiveTask,
  AgentSnapshot,
  AssistantContent,
  Event,
  Message,
  SessionSnapshot,
  TranscriptItem,
  TranscriptPage,
  UserContent,
} from "@hermesh/her-protocol";

/** 客户端环缓冲：只留最近这么多行，更早的从前面丢掉。 */
export const LOG_RING = 2000;

/** 一行正文的上限。这是体积限制，不是打码。 */
const BODY_CAP = 32_000;

/** 和 hub 里 progress_tail 一样，进度正文最多留这么多。 */
const PROGRESS_CAP = 16 * 1024;

export const LOG_TYPES = ["thinking", "tool", "progress", "task", "error", "approval", "compaction", "mcp", "agent"] as const;

export type LogType = (typeof LOG_TYPES)[number];

export type LogRow = {
  id: string;
  /** 0：来自 transcript，没有事件序号。 */
  seq: number;
  /** 0：快照里还没有时间。 */
  ts: number;
  type: LogType;
  /** 主会话，或子代理自己的 id。 */
  sessionId: string;
  summary: string;
  body: string;
  live: boolean;
  /** 脚本里的调用挂在这条 run_code 下面。聊天转录不收这些行。 */
  parentCallId?: string;
};

export type LogBook = {
  rows: LogRow[];
  sessionId: string;
  /** session/history 的游标；没有更早的就是 null。 */
  before: string | null;
  /** 主会话已应用的最大 seq。小于等于它的事件不再进。 */
  seenSeq: number;
  /** tool_call_args 没有 call_id，用消息和 index 对上刚开始的调用。 */
  toolAt: Record<string, string>;
};

export function emptyLogBook(): LogBook {
  return { rows: [], sessionId: "", before: null, seenSeq: 0, toolAt: {} };
}

function clip(s: string, n: number): string {
  if (s.length <= n) return s;
  return s.slice(0, n) + "\n…[truncated]";
}

function oneLine(s: string, n = 160): string {
  const line = s.split(/\r?\n/).map((x) => x.trim()).find(Boolean) ?? "";
  return line.length > n ? line.slice(0, n - 1) + "…" : line;
}

function pretty(v: unknown): string {
  if (v == null) return "";
  if (typeof v === "string") return v;
  try {
    return JSON.stringify(v, null, 2);
  } catch {
    return String(v);
  }
}

function textOf(content: UserContent[] | undefined): string {
  return (content ?? []).flatMap((c) => (c.type === "text" && c.text ? [c.text] : [])).join("\n");
}

/** 事件上的 parent_call_id；空的不当成父调用。已有行的父 id 留着。 */
function nest(parent: string | null | undefined, prev?: LogRow): string | undefined {
  if (parent && parent.length > 0) return parent;
  return prev?.parentCallId;
}

type ScriptCall = { call_id?: string; name?: string; output?: string };

/** run_code 结果 details.script_calls。重开日志页时从这里展开子行。 */
function scriptCalls(details: unknown): ScriptCall[] {
  let value = details;
  if (typeof value === "string") {
    try {
      value = JSON.parse(value);
    } catch {
      return [];
    }
  }
  if (!value || typeof value !== "object" || Array.isArray(value)) return [];
  const calls = (value as { script_calls?: unknown }).script_calls;
  if (!Array.isArray(calls)) return [];
  return calls.filter((c): c is ScriptCall => !!c && typeof c === "object");
}

function mergeText(body: string, extra: string, cap = BODY_CAP): string {
  if (!extra) return body;
  if (body.endsWith(extra)) return body;
  return clip(body ? `${body}\n${extra}` : extra, cap);
}

function upsert(rows: LogRow[], row: LogRow): LogRow[] {
  const i = rows.findIndex((r) => r.id === row.id);
  if (i < 0) return [...rows, row];
  const next = rows.slice();
  next[i] = row;
  return next;
}

function trim(rows: LogRow[]): LogRow[] {
  return rows.length > LOG_RING ? rows.slice(rows.length - LOG_RING) : rows;
}

function row(part: Omit<LogRow, "seq" | "ts" | "live"> & { seq?: number; ts?: number; live?: boolean }): LogRow {
  return { seq: 0, ts: 0, live: false, ...part };
}

/** 子代理转发给主会话的只有这三类工具事件，思考和进度不进日志。 */
function forwardedTool(type: Event["type"]): boolean {
  return type === "tool_started" || type === "tool_running" || type === "tool_completed";
}

function thinkingFrom(sessionId: string, messageId: string, blocks: AssistantContent[], ts: number): LogRow | null {
  const parts = blocks.filter((b) => b.type === "thinking");
  if (parts.length === 0) return null;
  const redacted = parts.every((b) => b.type === "thinking" && b.redacted);
  const text = parts.map((b) => (b.type === "thinking" ? b.text : "")).filter(Boolean).join("\n\n");
  return row({
    id: `think:${sessionId}:${messageId}`,
    ts,
    type: "thinking",
    sessionId,
    summary: redacted ? "withheld" : oneLine(text) || "…",
    body: redacted ? "" : text,
  });
}

function toolFromCall(sessionId: string, id: string, name: string, args: unknown, ts: number, title?: string): LogRow {
  const body = typeof args === "string" ? args : pretty(args);
  return row({
    id: `tool:${sessionId}:${id}`,
    ts,
    type: "tool",
    sessionId,
    summary: title || name || id,
    body,
  });
}

function applyToolResult(
  rows: LogRow[],
  sessionId: string,
  result: { call_id: string; content: UserContent[]; tool_name: string; ts: number; details?: unknown },
): LogRow[] {
  const text = textOf(result.content);
  const id = `tool:${sessionId}:${result.call_id}`;
  const prev = rows.find((r) => r.id === id);
  let next = upsert(rows, row({
    id,
    ts: result.ts,
    type: "tool",
    sessionId,
    summary: prev?.summary || result.tool_name,
    body: mergeText(prev?.body ?? "", text),
    parentCallId: prev?.parentCallId,
    live: false,
  }));
  return expandScriptCalls(next, sessionId, result.call_id, result.ts, result.details);
}

function expandScriptCalls(rows: LogRow[], sessionId: string, parent: string, ts: number, details: unknown): LogRow[] {
  let next = rows;
  for (const call of scriptCalls(details)) {
    if (!call.call_id) continue;
    const child = `tool:${sessionId}:${call.call_id}`;
    const had = next.find((r) => r.id === child);
    next = upsert(next, row({
      id: child,
      seq: had?.seq,
      ts,
      type: "tool",
      sessionId,
      summary: had?.summary || call.name || call.call_id,
      body: had?.body ? mergeText(had.body, call.output || "") : call.output || "",
      parentCallId: parent,
      live: false,
    }));
  }
  return next;
}

function applyMessage(rows: LogRow[], sessionId: string, messageId: string, message: Message): LogRow[] {
  if (message.role === "user") return rows;
  if (message.role === "tool_result") return applyToolResult(rows, sessionId, message);
  let next = rows;
  const thought = thinkingFrom(sessionId, messageId, message.content, message.ts);
  if (thought) {
    const prev = next.find((r) => r.id === thought.id);
    next = upsert(next, { ...thought, seq: prev?.seq ?? 0, live: false });
  }
  for (const block of message.content) {
    if (block.type !== "tool_call") continue;
    const id = `tool:${sessionId}:${block.id}`;
    const prev = next.find((r) => r.id === id);
    const body = pretty(block.arguments);
    next = upsert(next, row({
      id,
      seq: prev?.seq,
      ts: message.ts,
      type: "tool",
      sessionId,
      summary: prev?.summary && prev.summary !== block.name ? prev.summary : block.name,
      // 已经写下的结果留着，只用完整参数补上还在流式里的那一行。
      body: prev && !prev.live ? prev.body : body || prev?.body || "",
      live: prev?.live ?? false,
    }));
  }
  if (message.error) {
    next = upsert(next, row({
      id: `err:${sessionId}:msg:${messageId}`,
      ts: message.ts,
      type: "error",
      sessionId,
      summary: oneLine(message.error.message) || message.error.kind,
      body: message.error.message,
    }));
  }
  return next;
}

function transcriptRows(items: TranscriptItem[], sessionId: string, toolsOnly: boolean): LogRow[] {
  let rows: LogRow[] = [];
  for (const item of items) {
    if (item.type === "message") {
      if (toolsOnly && item.message.role === "assistant") {
        const calls = item.message.content.filter((b) => b.type === "tool_call");
        if (calls.length === 0) continue;
        rows = applyMessage(rows, sessionId, item.message_id, { ...item.message, content: calls });
        continue;
      }
      if (toolsOnly) {
        if (item.message.role === "tool_result") rows = applyMessage(rows, sessionId, item.message_id, item.message);
        continue;
      }
      rows = applyMessage(rows, sessionId, item.message_id, item.message);
    } else if (item.type === "tool_result") {
      rows = applyToolResult(rows, sessionId, item.result);
    } else if (item.type === "task_end" && !toolsOnly) {
      const failed = item.outcome === "failed";
      const detail = item.error?.message || item.reason || item.outcome;
      rows = upsert(rows, row({
        id: `task:${sessionId}:${item.task_id}:end`,
        ts: item.ts,
        type: failed ? "error" : "task",
        sessionId,
        summary: oneLine(detail) || item.outcome,
        body: item.error ? `${item.error.kind}: ${item.error.message}` : detail,
      }));
    }
  }
  return rows;
}

function taskRows(rows: LogRow[], sessionId: string, task: ActiveTask | null | undefined, toolsOnlyThinking: boolean): LogRow[] {
  if (!task) return rows;
  let next = rows;
  const messageId = task.streaming?.message_id;
  if (!toolsOnlyThinking && messageId) {
    for (const block of task.streaming?.blocks ?? []) {
      if (block.type === "thinking" && block.text) {
        next = upsert(next, row({
          id: `think:${sessionId}:${messageId}`,
          type: "thinking",
          sessionId,
          summary: oneLine(block.text) || "…",
          body: block.text,
          live: true,
        }));
      } else if (block.type === "tool_call") {
        const made = toolFromCall(sessionId, block.call_id, block.name, block.args_json, 0);
        const prev = next.find((r) => r.id === made.id);
        next = upsert(next, { ...made, summary: prev?.summary || made.summary, body: block.args_json || prev?.body || "", live: true, seq: prev?.seq ?? 0 });
      }
    }
  }
  for (const tool of task.tools ?? []) {
    const id = `tool:${sessionId}:${tool.call_id}`;
    const prev = next.find((r) => r.id === id);
    next = upsert(next, row({
      id,
      seq: prev?.seq,
      type: "tool",
      sessionId,
      summary: tool.title || tool.name,
      body: pretty(tool.args) || prev?.body || "",
      live: tool.running,
    }));
    if (tool.progress_tail) {
      next = upsert(next, row({
        id: `prog:${sessionId}:${tool.call_id}`,
        type: "progress",
        sessionId,
        summary: oneLine(tool.progress_tail) || "…",
        body: clip(tool.progress_tail, PROGRESS_CAP),
        live: tool.running,
      }));
    }
  }
  if (!toolsOnlyThinking) {
    for (const approval of task.approvals ?? []) {
      next = upsert(next, row({
        id: `approval:${sessionId}:${approval.call_id}`,
        type: "approval",
        sessionId,
        summary: oneLine(approval.summary) || approval.name,
        body: [approval.summary, approval.reason, pretty(approval.args)].filter(Boolean).join("\n"),
        live: true,
      }));
    }
  }
  return next;
}

function agentRows(rows: LogRow[], parent: string, agent: AgentSnapshot): LogRow[] {
  let next = rows;
  next = transcriptRows(agent.transcript.items, agent.agent_id, true).reduce((acc, r) => upsert(acc, r), next);
  next = taskRows(next, agent.agent_id, agent.active_task, true);
  const detail = [agent.description, agent.summary, agent.error?.message].filter(Boolean).join("\n");
  next = upsert(next, row({
    id: `agent:${parent}:${agent.agent_id}`,
    ts: agent.since,
    type: "agent",
    sessionId: agent.agent_id,
    summary: `${agent.name} ${agent.status}`,
    body: detail,
    live: agent.status === "running",
  }));
  return next;
}

/** 快照种下「现在」和最近一段 transcript。更早的用 prependLogHistory。 */
export function seedLog(snapshot: SessionSnapshot): LogBook {
  const sessionId = snapshot.session.session_id;
  let rows = transcriptRows(snapshot.transcript.items, sessionId, false);
  for (const server of snapshot.mcp_servers ?? []) {
    rows = upsert(rows, row({
      id: `mcp:${sessionId}:${server.server}`,
      type: "mcp",
      sessionId,
      summary: `${server.server} ${server.state}`,
      body: server.error || (server.tools ? `${server.tools} tools` : ""),
      live: server.state === "starting",
    }));
  }
  for (const agent of snapshot.agents ?? []) rows = agentRows(rows, sessionId, agent);
  rows = taskRows(rows, sessionId, snapshot.active_task, false);
  return {
    rows: trim(rows),
    sessionId,
    before: snapshot.transcript.before ?? null,
    seenSeq: snapshot.last_seq,
    toolAt: {},
  };
}

/**
 * 更早的 transcript 插到前面。已有的 id 不重复。
 * 这一页放不下时只留最靠近现在的那些，并把游标清掉，避免下次从缺口后面接着读。
 */
export function prependLogHistory(book: LogBook, page: TranscriptPage): LogBook {
  if (!book.sessionId) return book;
  const older = transcriptRows(page.items, book.sessionId, false);
  const have = new Set(book.rows.map((r) => r.id));
  const fresh = older.filter((r) => !have.has(r.id));
  const room = LOG_RING - book.rows.length;
  if (room <= 0) return { ...book, before: null };
  if (fresh.length > room) return { ...book, rows: [...fresh.slice(fresh.length - room), ...book.rows], before: null };
  return { ...book, rows: [...fresh, ...book.rows], before: page.before ?? null };
}

function place(rows: LogRow[], made: LogRow, prev?: LogRow): LogRow[] {
  return upsert(rows, {
    ...made,
    seq: made.seq || prev?.seq || 0,
    ts: made.ts || prev?.ts || 0,
    body: made.body,
  });
}

function project(rows: LogRow[], sessionId: string, event: Event, seq: number, ts: number, toolAt: Record<string, string>): LogRow[] {
  switch (event.type) {
    case "message_delta": {
      const delta = event.delta;
      if (delta.type === "text") return rows;
      if (delta.type === "thinking") {
        const id = `think:${sessionId}:${event.message_id}`;
        const prev = rows.find((r) => r.id === id);
        const body = clip((prev?.body ?? "") + delta.text, BODY_CAP);
        return place(rows, row({ id, seq, ts, type: "thinking", sessionId, summary: oneLine(body) || "…", body, live: true }));
      }
      if (delta.type === "tool_call_start") {
        toolAt[`${sessionId}:${event.message_id}:${delta.index}`] = delta.call_id;
        const id = `tool:${sessionId}:${delta.call_id}`;
        const prev = rows.find((r) => r.id === id);
        return place(rows, row({ id, seq, ts, type: "tool", sessionId, summary: delta.name, body: prev?.body ?? "", live: true }));
      }
      const callId = toolAt[`${sessionId}:${event.message_id}:${delta.index}`];
      if (!callId) return rows;
      const id = `tool:${sessionId}:${callId}`;
      const prev = rows.find((r) => r.id === id);
      const body = clip((prev?.body ?? "") + delta.json, BODY_CAP);
      return place(rows, row({ id, seq, ts, type: "tool", sessionId, summary: prev?.summary || callId, body, live: true }));
    }
    case "message_completed":
      return applyMessage(rows, sessionId, event.message_id, event.message).map((r) =>
        r.id === `think:${sessionId}:${event.message_id}` ? { ...r, live: false, seq: r.seq || seq, ts: r.ts || ts } : r,
      );
    case "tool_started": {
      const id = `tool:${sessionId}:${event.call_id}`;
      const prev = rows.find((r) => r.id === id);
      return place(rows, row({
        id, seq, ts, type: "tool", sessionId, summary: event.title || event.name, body: pretty(event.args), parentCallId: nest(event.parent_call_id, prev), live: true,
      }));
    }
    case "tool_running": {
      const id = `tool:${sessionId}:${event.call_id}`;
      const prev = rows.find((r) => r.id === id);
      return place(rows, row({
        id, seq, ts, type: "tool", sessionId, summary: prev?.summary || event.call_id, body: prev?.body ?? "", parentCallId: nest(event.parent_call_id, prev), live: true,
      }));
    }
    case "tool_progress": {
      const id = `prog:${sessionId}:${event.call_id}`;
      const prev = rows.find((r) => r.id === id);
      const body = clip((prev?.body ?? "") + event.text, PROGRESS_CAP);
      return place(rows, row({ id, seq, ts, type: "progress", sessionId, summary: oneLine(body) || "…", body, parentCallId: nest(event.parent_call_id, prev), live: true }));
    }
    case "tool_completed": {
      const id = `tool:${sessionId}:${event.call_id}`;
      const prev = rows.find((r) => r.id === id);
      const text = textOf(event.result.content);
      let next = place(rows, row({
        id,
        seq,
        ts,
        type: "tool",
        sessionId,
        summary: prev?.summary || event.result.tool_name,
        body: mergeText(prev?.body ?? "", text),
        parentCallId: nest(event.parent_call_id, prev),
        live: false,
      }));
      if (!event.parent_call_id) next = expandScriptCalls(next, sessionId, event.call_id, ts, event.result.details);
      return next;
    }
    case "task_started":
      return place(rows, row({ id: `task:${sessionId}:${event.task_id}:started`, seq, ts, type: "task", sessionId, summary: "started", body: "" }));
    case "turn_started":
      return place(rows, row({ id: `task:${sessionId}:${event.task_id}:turn:${event.turn}`, seq, ts, type: "task", sessionId, summary: `turn ${event.turn}`, body: "" }));
    case "turn_completed":
      return place(rows, row({ id: `task:${sessionId}:${event.task_id}:turn:${event.turn}:done`, seq, ts, type: "task", sessionId, summary: `turn ${event.turn} completed`, body: "" }));
    case "task_completed":
      return place(rows, row({ id: `task:${sessionId}:${event.task_id}:completed`, seq, ts, type: "task", sessionId, summary: event.reason || "completed", body: event.last_message ?? "" }));
    case "task_interrupted":
      return place(rows, row({ id: `task:${sessionId}:${event.task_id}:interrupted`, seq, ts, type: "task", sessionId, summary: "interrupted", body: "" }));
    case "task_failed":
      return place(rows, row({
        id: `task:${sessionId}:${event.task_id}:failed`,
        seq, ts, type: "error", sessionId,
        summary: oneLine(event.error.message) || event.error.kind,
        body: `${event.error.kind}: ${event.error.message}`,
      }));
    case "stream_retry":
      return place(rows, row({
        id: `err:${sessionId}:${seq}`,
        seq, ts, type: "error", sessionId,
        summary: `retry in ${event.delay_ms}ms`,
        body: `${event.error.kind}: ${event.error.message}`,
      }));
    case "warning":
      return place(rows, row({ id: `err:${sessionId}:${seq}`, seq, ts, type: "error", sessionId, summary: oneLine(event.message) || "warning", body: event.message }));
    case "model_failover": {
      const summary = event.kind === "recover" ? `recover ${event.from_model} → ${event.to_model}` : `failover ${event.from_model} → ${event.to_model}`;
      const body = [`failures=${event.failures}`, event.timeout ? "timeout" : "", event.cooldown_until_ms ? `cooldown_until_ms=${event.cooldown_until_ms}` : ""].filter(Boolean).join(" ");
      return place(rows, row({ id: `failover:${sessionId}:${seq}`, seq, ts, type: "task", sessionId, summary, body }));
    }
    case "approval_requested":
      return place(rows, row({
        id: `approval:${sessionId}:${event.call_id}`,
        seq, ts, type: "approval", sessionId,
        summary: oneLine(event.summary) || event.name,
        body: [event.summary, event.reason, pretty(event.args)].filter(Boolean).join("\n"),
        parentCallId: nest(event.parent_call_id),
        live: true,
      }));
    case "approval_resolved":
      return place(rows, row({
        id: `approval:${sessionId}:${event.call_id}`,
        seq, ts, type: "approval", sessionId,
        summary: oneLine(pretty(event.decision)) || "resolved",
        body: pretty(event.decision),
        parentCallId: nest(event.parent_call_id, rows.find((r) => r.id === `approval:${sessionId}:${event.call_id}`)),
        live: false,
      }));
    case "approval_refused":
      return place(rows, row({
        id: `approval:${sessionId}:${event.call_id}`,
        seq, ts, type: "approval", sessionId,
        summary: oneLine(event.reason || event.summary) || "refused",
        body: [event.summary, event.reason].filter(Boolean).join("\n"),
        live: false,
      }));
    case "compaction_started":
      return place(rows, row({ id: `compact:${sessionId}:${seq}`, seq, ts, type: "compaction", sessionId, summary: event.reason, body: "", live: true }));
    case "compaction_completed":
      return place(rows, row({
        id: `compact:${sessionId}:${seq}`, seq, ts, type: "compaction", sessionId,
        summary: oneLine(event.summary) || event.reason,
        body: event.summary,
      }));
    case "compaction_failed":
      return place(rows, row({
        id: `compact:${sessionId}:${seq}`, seq, ts, type: "compaction", sessionId,
        summary: oneLine(event.error.message) || event.reason,
        body: `${event.error.kind}: ${event.error.message}`,
      }));
    case "mcp_server_status":
      return place(rows, row({
        id: `mcp:${sessionId}:${event.server}`,
        seq, ts, type: "mcp", sessionId,
        summary: `${event.server} ${event.state}`,
        body: event.error || (event.tools ? `${event.tools} tools` : ""),
        live: event.state === "starting",
      }));
    case "agent_started":
      return place(rows, row({
        id: `agent:${sessionId}:${event.agent_id}`,
        seq, ts, type: "agent", sessionId: event.agent_id,
        summary: `${event.name} running`,
        body: event.description ?? "",
        live: true,
      }));
    case "agent_status":
      return place(rows, row({
        id: `agent:${sessionId}:${event.agent_id}`,
        seq, ts, type: "agent", sessionId: event.agent_id,
        summary: `${event.name} ${event.status}`,
        body: [event.summary, event.error?.message].filter(Boolean).join("\n"),
        live: event.status === "running",
      }));
    case "agent_event":
      if (!forwardedTool(event.event.type)) return rows;
      return project(rows, event.agent_id, event.event, seq, ts, toolAt);
    // 会话元数据和回复正文不进日志。
    case "archived_changed":
    case "card_changed":
    case "context_reported":
    case "doc_opened":
    case "idle":
    case "input_withdrawn":
    case "message_started":
    case "queue_changed":
    case "routine_ended":
    case "routine_event":
    case "routine_started":
    case "session_closed":
    case "session_rewound":
    case "session_started":
    case "settings_changed":
    case "title_changed":
    default:
      return rows;
  }
}

/** 冷连接上的一条事件。seq 已经进过快照的丢掉。原地更新不改变顺序。 */
export function applyLogEvent(book: LogBook, event: Event): LogBook {
  if (!book.sessionId || event.seq <= book.seenSeq) return book;
  const toolAt = { ...book.toolAt };
  const rows = project(book.rows, book.sessionId, event, event.seq, event.ts, toolAt);
  return { ...book, rows: trim(rows), seenSeq: event.seq, toolAt };
}

/** 导出成纯文本。warning 由界面写上：里面可能有命令、文件内容和密钥。 */
export function formatLog(rows: LogRow[], warning?: string): string {
  const head = warning ? `# ${warning}\n\n` : "";
  const blocks = rows.map((r) => {
    const when = r.ts > 0 ? new Date(r.ts).toISOString() : "-";
    const seq = r.seq > 0 ? String(r.seq) : "-";
    const line = `${seq}\t${when}\t${r.type}\t${r.sessionId}\t${r.summary}`;
    return r.body ? `${line}\n${r.body.split("\n").map((l) => `  ${l}`).join("\n")}` : line;
  });
  return head + blocks.join("\n\n") + (blocks.length ? "\n" : "");
}

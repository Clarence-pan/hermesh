import assert from "node:assert/strict";
import { test } from "node:test";
import type { AssistantContent, Event, EventMsg, SessionSnapshot, TranscriptItem, TranscriptPage, Usage } from "@hermesh/her-protocol";
import { applyLogEvent, emptyLogBook, formatLog, LOG_RING, prependLogHistory, seedLog, type LogBook } from "./logs.ts";

const usage: Usage = { input: 1, output: 1, cache_read: 0, cache_write: 0, cost: { currency: "USD", input: 0, output: 0, cache_read: 0, cache_write: 0, total: 0 } };

function ev(seq: number, msg: EventMsg): Event {
  return { seq, ts: 1_700_000_000_000 + seq, ...msg } as Event;
}

function snap(over: Partial<SessionSnapshot> = {}): SessionSnapshot {
  return {
    last_seq: 4,
    session: { session_id: "s", cwd: "/w", session_file: "/f", model: "m", thinking: "off", permission_mode: "manual", context_window: 1000, archived: false },
    transcript: { items: [], before: "cursor-1" },
    usage: { per_model: {} },
    ...over,
  } as SessionSnapshot;
}

const thought = (text: string, redacted = false): AssistantContent => ({ type: "thinking", text, ...(redacted ? { redacted: true } : {}) });
const call = (id: string, name: string, args: unknown): AssistantContent => ({ type: "tool_call", id, name, arguments: args });

test("snapshot seeds streaming thinking, progress and earlier turns", () => {
  const items: TranscriptItem[] = [
    { type: "message", message_id: "a1", message: { role: "assistant", content: [thought("plan the edit"), call("c1", "bash", { cmd: "ls" })], provider: "p", api: "a", model: "m", usage, stop_reason: "tool_use", ts: 10 } },
    { type: "tool_result", call_id: "c1", result: { call_id: "c1", tool_name: "bash", content: [{ type: "text", text: "src\n" }], is_error: false, ts: 11 } },
    { type: "task_end", task_id: "t0", outcome: "failed", ts: 12, error: { kind: "unknown", message: "boom", retryable: false } },
  ];
  const book = seedLog(snap({
    transcript: { items, before: "c0" },
    active_task: {
      task_id: "t1",
      turn: 2,
      streaming: { message_id: "live", blocks: [{ type: "thinking", index: 0, text: "still thinking" }, { type: "text", index: 1, text: "the reply itself" }] },
      tools: [{ call_id: "c2", name: "bash", title: "bash · npm test", category: "execute", args: { cmd: "npm test" }, running: true, progress_tail: "PASS src\nFAIL one" }],
    },
  }));
  const thinking = book.rows.filter((r) => r.type === "thinking");
  assert.equal(thinking.length, 2);
  assert.equal(thinking[0].summary, "plan the edit");
  assert.equal(thinking[0].live, false);
  assert.equal(thinking[1].summary, "still thinking");
  assert.equal(thinking[1].live, true);
  assert.equal(book.rows.some((r) => r.body.includes("the reply itself")), false);
  const tool = book.rows.find((r) => r.id === "tool:s:c1");
  assert.ok(tool);
  assert.match(tool.body, /"cmd": "ls"/);
  assert.match(tool.body, /src/);
  assert.equal(tool.live, false);
  const running = book.rows.find((r) => r.id === "tool:s:c2");
  assert.equal(running?.summary, "bash · npm test");
  assert.equal(running?.live, true);
  assert.match(running?.body ?? "", /npm test/);
  const progress = book.rows.find((r) => r.id === "prog:s:c2");
  assert.equal(progress?.type, "progress");
  assert.match(progress?.body ?? "", /FAIL one/);
  const failed = book.rows.find((r) => r.type === "error");
  assert.equal(failed?.summary, "boom");
  assert.equal(book.before, "c0");
  assert.equal(book.seenSeq, 4);
});

test("thinking deltas collapse into one live row and text deltas are ignored", () => {
  let book = seedLog(snap({ last_seq: 1, transcript: { items: [] } }));
  book = applyLogEvent(book, ev(2, { type: "message_delta", message_id: "m", delta: { type: "text", index: 0, text: "hello" } }));
  assert.equal(book.rows.length, 0);
  book = applyLogEvent(book, ev(3, { type: "message_delta", message_id: "m", delta: { type: "thinking", index: 0, text: "first " } }));
  book = applyLogEvent(book, ev(4, { type: "message_delta", message_id: "m", delta: { type: "thinking", index: 0, text: "second" } }));
  assert.equal(book.rows.length, 1);
  assert.equal(book.rows[0].body, "first second");
  assert.equal(book.rows[0].live, true);
  assert.equal(book.rows[0].seq, 4);
  book = applyLogEvent(book, ev(4, { type: "message_delta", message_id: "m", delta: { type: "thinking", index: 0, text: "again" } }));
  assert.equal(book.rows[0].body, "first second");
});

test("tool args, progress and completion stay on stable rows", () => {
  let book = seedLog(snap({ last_seq: 0, transcript: { items: [] } }));
  book = applyLogEvent(book, ev(1, { type: "message_delta", message_id: "m", delta: { type: "tool_call_start", index: 1, call_id: "c", name: "bash" } }));
  book = applyLogEvent(book, ev(2, { type: "message_delta", message_id: "m", delta: { type: "tool_call_args", index: 1, json: "{\"cmd\":\"rm " } }));
  book = applyLogEvent(book, ev(3, { type: "message_delta", message_id: "m", delta: { type: "tool_call_args", index: 1, json: "-rf /tmp\"}" } }));
  book = applyLogEvent(book, ev(4, { type: "tool_progress", call_id: "c", text: "removing\n" }));
  book = applyLogEvent(book, ev(5, { type: "tool_progress", call_id: "c", text: "done" }));
  book = applyLogEvent(book, ev(6, { type: "tool_completed", call_id: "c", result: { call_id: "c", tool_name: "bash", content: [{ type: "text", text: "ok" }], is_error: false, ts: 6 } }));
  const tool = book.rows.find((r) => r.id === "tool:s:c");
  assert.equal(tool?.live, false);
  assert.match(tool?.body ?? "", /rm -rf \/tmp/);
  assert.match(tool?.body ?? "", /ok/);
  const progress = book.rows.find((r) => r.type === "progress");
  assert.equal(progress?.body, "removing\ndone");
  assert.equal(book.rows.filter((r) => r.id === "tool:s:c").length, 1);
});

test("sub-agent rows are only forwarded tool events", () => {
  let book = seedLog(snap({ last_seq: 0, transcript: { items: [] } }));
  const nestedThink = ev(9, { type: "message_delta", message_id: "am", delta: { type: "thinking", index: 0, text: "secret plan" } });
  book = applyLogEvent(book, ev(1, { type: "agent_event", agent_id: "ag1", event: nestedThink }));
  assert.equal(book.rows.length, 0);
  book = applyLogEvent(book, ev(2, { type: "agent_started", agent_id: "ag1", call_id: "spawn", name: "researcher", description: "look up", session_file: "/a" }));
  book = applyLogEvent(book, ev(3, {
    type: "agent_event",
    agent_id: "ag1",
    event: ev(1, { type: "tool_started", call_id: "ac", name: "read", title: "read notes.md", category: "read", args: { path: "notes.md" } }),
  }));
  const tool = book.rows.find((r) => r.type === "tool");
  assert.equal(tool?.sessionId, "ag1");
  assert.equal(tool?.summary, "read notes.md");
  assert.match(tool?.body ?? "", /notes\.md/);
  assert.equal(book.rows.find((r) => r.type === "agent")?.summary, "researcher running");
  assert.equal(book.rows.some((r) => r.body.includes("secret plan")), false);
});

test("history prepends without duplicating and stops at the ring", () => {
  const book = seedLog(snap({
    last_seq: 2,
    transcript: { items: [{ type: "message", message_id: "a1", message: { role: "assistant", content: [thought("now")], provider: "p", api: "a", model: "m", usage, stop_reason: "stop", ts: 3 } }] },
  }));
  const page: TranscriptPage = {
    before: "older",
    items: [
      { type: "message", message_id: "a0", message: { role: "assistant", content: [thought("earlier")], provider: "p", api: "a", model: "m", usage, stop_reason: "stop", ts: 1 } },
      { type: "message", message_id: "a1", message: { role: "assistant", content: [thought("now")], provider: "p", api: "a", model: "m", usage, stop_reason: "stop", ts: 3 } },
    ],
  };
  const next = prependLogHistory(book, page);
  assert.deepEqual(next.rows.map((r) => r.summary), ["earlier", "now"]);
  assert.equal(next.before, "older");
  assert.equal(next.seenSeq, 2);

  const full: LogBook = { ...emptyLogBook(), sessionId: "s", rows: Array.from({ length: LOG_RING }, (_, i) => ({ id: `r${i}`, seq: i, ts: 1, type: "task" as const, sessionId: "s", summary: String(i), body: "", live: false })) };
  const dropped = prependLogHistory(full, page);
  assert.equal(dropped.rows.length, LOG_RING);
  assert.equal(dropped.before, null);
  assert.equal(dropped.rows[0].id, "r0");
});

test("the ring drops the oldest row when a new one arrives", () => {
  let book = seedLog(snap({ last_seq: 0, transcript: { items: [] } }));
  for (let i = 1; i <= LOG_RING + 1; i++) {
    book = applyLogEvent(book, ev(i, { type: "warning", message: `w${i}` }));
  }
  assert.equal(book.rows.length, LOG_RING);
  assert.equal(book.rows[0].summary, "w2");
  assert.equal(book.rows.at(-1)?.summary, `w${LOG_RING + 1}`);
  const before = book.rows.map((r) => r.id);
  book = applyLogEvent(book, ev(LOG_RING + 2, { type: "tool_progress", call_id: "nope", text: "x" }));
  book = applyLogEvent(book, ev(LOG_RING + 3, { type: "tool_progress", call_id: "nope", text: "y" }));
  assert.equal(book.rows.filter((r) => r.type === "progress").length, 1);
  assert.equal(book.rows.find((r) => r.type === "progress")?.body, "xy");
  assert.ok(before.includes(book.rows[0].id));
});

test("a model failover is one task row", () => {
  let book = seedLog(snap({ last_seq: 0, transcript: { items: [] } }));
  book = applyLogEvent(book, ev(1, { type: "model_failover", from_model: "openai/gpt", to_model: "anthropic/claude", to_thinking: "low", failures: 3, cooldown_until_ms: 9, timeout: true, kind: "failover" }));
  assert.equal(book.rows.length, 1);
  assert.equal(book.rows[0].type, "task");
  assert.equal(book.rows[0].summary, "failover openai/gpt → anthropic/claude");
  assert.match(book.rows[0].body, /failures=3/);
  assert.match(book.rows[0].body, /timeout/);
  book = applyLogEvent(book, ev(2, { type: "model_failover", from_model: "anthropic/claude", to_model: "openai/gpt", to_thinking: "off", failures: 0, cooldown_until_ms: 0, kind: "recover" }));
  assert.equal(book.rows[1].summary, "recover anthropic/claude → openai/gpt");
});

test("export keeps full arguments and carries the warning", () => {
  let book = seedLog(snap({ last_seq: 0, transcript: { items: [] } }));
  book = applyLogEvent(book, ev(1, { type: "tool_started", call_id: "c", name: "bash", title: "bash", category: "execute", args: { cmd: "echo secret-token" } }));
  const text = formatLog(book.rows, "This export may contain commands, file contents and secrets.");
  assert.match(text, /This export may contain commands, file contents and secrets/);
  assert.match(text, /secret-token/);
  assert.doesNotMatch(text, /\*\*\*/);
});

test("inner tool calls nest under run_code and replay from details", () => {
  let book = seedLog(snap({ last_seq: 0, transcript: { items: [] } }));
  book = applyLogEvent(book, ev(1, { type: "tool_started", call_id: "c", name: "run_code", title: "run_code", category: "read", args: { code: "return 1" } }));
  book = applyLogEvent(book, ev(2, { type: "tool_started", call_id: "c:1", name: "read", title: "read secret.txt", category: "read", args: { path: "secret.txt" }, parent_call_id: "c" }));
  book = applyLogEvent(book, ev(3, {
    type: "tool_completed",
    call_id: "c",
    result: {
      call_id: "c",
      tool_name: "run_code",
      content: [{ type: "text", text: "chars=3" }],
      is_error: false,
      ts: 3,
      details: { script_calls: [{ call_id: "c:1", name: "read", ok: true, ms: 4, output: "abc" }] },
    },
  }));
  const inner = book.rows.find((r) => r.id === "tool:s:c:1");
  assert.equal(inner?.parentCallId, "c");
  assert.equal(inner?.summary, "read secret.txt");
  assert.match(inner?.body ?? "", /abc/);
  const seeded = seedLog(snap({
    last_seq: 1,
    transcript: {
      items: [{
        type: "tool_result",
        call_id: "c",
        result: {
          call_id: "c",
          tool_name: "run_code",
          content: [{ type: "text", text: "chars=3" }],
          is_error: false,
          ts: 3,
          details: { script_calls: [{ call_id: "c:1", name: "read", ok: true, ms: 4, output: "abc" }] },
        },
      }],
    },
  }));
  assert.equal(seeded.rows.find((r) => r.id === "tool:s:c:1")?.parentCallId, "c");
});

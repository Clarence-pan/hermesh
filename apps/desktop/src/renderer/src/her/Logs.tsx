import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { applyLogEvent, emptyLogBook, formatLog, LOG_RING, LOG_TYPES, openCallTransport, prependLogHistory, RpcClient, seedLog, type LogBook, type LogRow, type LogType } from "@hermesh/her-client";
import type { EventClass, SessionSnapshot } from "@hermesh/her-protocol";
import { local } from "../api";
import { errorText } from "../store";
import { herAdapter } from "./adapter";
import { useHer } from "./context";
import { reachable } from "./environments";

// 日志页自己的第二条 bots/open：只要这个标签还在，就订思考、工具参数和进度。
// 对话那条连接不改。关掉标签或离开这一页，这条连接跟着拆掉。

const retryIn = (failures: number) => Math.min(30_000, 1000 * 2 ** Math.max(0, failures - 1));

function useLogFeed(): { book: LogBook; error: string | null } {
  const her = useHer();
  const botId = her.bot?.id ?? "";
  const machineId = her.machine.machineId;
  const conversation = her.conversation;
  const live = reachable(her.machine) && !!her.machine.her?.running;
  const [book, setBook] = useState<LogBook>(emptyLogBook);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const failures = useRef(0);

  useEffect(() => {
    if (!botId || !live) return;
    let stop = false;
    setBook(emptyLogBook());
    setError(null);
    let current = emptyLogBook();
    let sessionId = "";
    let chain = Promise.resolve();
    let timer = 0;
    // onOpened 在赋值之后才跑；用盒子是为了让闭包在声明时就能引用。
    const rpc: { client: RpcClient | null } = { client: null };
    const run = (fn: () => Promise<void> | void) => {
      chain = chain.then(fn).catch((e) => {
        if (!stop) setError(errorText(e));
      });
    };
    const publish = () => setBook(current);
    // 冷打开：不带 after_seq。增量续传不重放 delta，日志会对不上。
    const transport = openCallTransport(herAdapter(local, machineId), {
      setup: [{
        method: "bots/open",
        params: {
          bot_id: botId,
          events: { exclude: ["text_delta"] as EventClass[] },
          history_limit: 40,
          ...(conversation ? { conversation } : {}),
        },
      }],
      onOpened: ([r]) => {
        run(async () => {
          if (stop || !r || "error" in r) {
            if (r && "error" in r) setError(r.error.message);
            return;
          }
          failures.current = 0;
          setError(null);
          const result = r.result as { session_id?: string; snapshot?: SessionSnapshot };
          if (!result.snapshot) return;
          current = seedLog(result.snapshot);
          sessionId = result.session_id || current.sessionId;
          publish();
          let guard = 0;
          while (current.before && current.rows.length < LOG_RING && guard < 40 && !stop) {
            const cursor = current.before;
            const page = await rpc.client?.request("session/history", { session_id: sessionId, before: cursor });
            if (!page) break;
            const next = prependLogHistory(current, page);
            if (next.before === cursor && next.rows.length === current.rows.length) break;
            current = next;
            publish();
            guard += 1;
          }
        });
      },
    });
    const client = new RpcClient(transport);
    rpc.client = client;
    client.on("session/event", (p) => {
      run(() => {
        if (stop || p.session_id !== sessionId) return;
        current = applyLogEvent(current, p.event);
        publish();
      });
    });
    const again = () => {
      if (stop) return;
      stop = true;
      transport.close();
      failures.current += 1;
      timer = window.setTimeout(() => setAttempt((a) => a + 1), retryIn(failures.current));
    };
    client.on("session/detached", (p) => {
      if (!sessionId || p.session_id === sessionId) again();
    });
    client.onClose(again);
    return () => {
      stop = true;
      window.clearTimeout(timer);
      transport.close();
    };
  }, [botId, machineId, conversation, live, attempt]);

  return { book, error };
}

function when(ts: number): string {
  if (ts <= 0) return "—";
  return new Date(ts).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

/** 日志标签。只在它挂着的时候才有第二条连接。 */
export function LogsTab() {
  const { t } = useTranslation("her");
  const { book, error } = useLogFeed();
  const [types, setTypes] = useState<Set<LogType>>(new Set());
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [paused, setPaused] = useState(false);
  const [warn, setWarn] = useState(false);
  const listRef = useRef<HTMLDivElement>(null);
  const q = query.trim().toLowerCase();
  const rows = useMemo(() => book.rows.filter((r) => {
    if (types.size > 0 && !types.has(r.type)) return false;
    if (!q) return true;
    return `${r.type}\n${r.sessionId}\n${r.summary}\n${r.body}`.toLowerCase().includes(q);
  }), [book.rows, types, q]);

  useLayoutEffect(() => {
    const el = listRef.current;
    if (!el || paused) return;
    el.scrollTop = el.scrollHeight;
  }, [rows, paused]);

  const onScroll = () => {
    const el = listRef.current;
    if (!el || paused) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight > 32) setPaused(true);
  };

  const resume = () => {
    setPaused(false);
    const el = listRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  };

  const toggleType = (type: LogType) => {
    setTypes((cur) => {
      const next = new Set(cur);
      if (next.has(type)) next.delete(type);
      else next.add(type);
      return next;
    });
  };

  const copyPicked = () => {
    const chosen = rows.filter((r) => picked.has(r.id));
    if (chosen.length === 0) return;
    void navigator.clipboard.writeText(formatLog(chosen));
  };

  const download = () => {
    const text = formatLog(book.rows, t("hp.log.exportWarning"));
    const blob = new Blob([text], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "her-log.txt";
    a.click();
    URL.revokeObjectURL(url);
    setWarn(false);
  };

  return (
    <div className="hp-log">
      <div className="hp-log-bar">
        <input className="hp-log-search" value={query} placeholder={t("hp.log.search")} aria-label={t("hp.log.search")} onChange={(e) => setQuery(e.target.value)} />
        <button type="button" className={paused ? "on" : ""} onClick={() => (paused ? resume() : setPaused(true))}>{paused ? t("hp.log.resume") : t("hp.log.pause")}</button>
        <button type="button" disabled={picked.size === 0} onClick={copyPicked}>{t("hp.log.copy")}</button>
        <button type="button" disabled={book.rows.length === 0} onClick={() => setWarn(true)}>{t("hp.log.export")}</button>
      </div>
      <div className="hp-log-types" role="toolbar" aria-label={t("hp.log.all")}>
        <button type="button" className={types.size === 0 ? "on" : ""} onClick={() => setTypes(new Set())}>{t("hp.log.all")}</button>
        {LOG_TYPES.map((type) => (
          <button key={type} type="button" className={types.has(type) ? "on" : ""} onClick={() => toggleType(type)}>{t(`hp.log.types.${type}`)}</button>
        ))}
      </div>
      {error && <p className="hp-log-err">{error}</p>}
      <div className="hp-log-list" ref={listRef} onScroll={onScroll}>
        {rows.length === 0 && <p className="hp-log-empty">{t("hp.log.empty")}</p>}
        {rows.map((r) => (
          <LogLine
            key={r.id}
            row={r}
            typeLabel={t(`hp.log.types.${r.type}`)}
            expanded={open.has(r.id)}
            picked={picked.has(r.id)}
            onToggle={() => setOpen((cur) => {
              const next = new Set(cur);
              if (next.has(r.id)) next.delete(r.id);
              else next.add(r.id);
              return next;
            })}
            onPick={() => setPicked((cur) => {
              const next = new Set(cur);
              if (next.has(r.id)) next.delete(r.id);
              else next.add(r.id);
              return next;
            })}
          />
        ))}
      </div>
      {paused && (
        <button type="button" className="hp-log-bottom" onClick={resume}>{t("hp.log.bottom")}</button>
      )}
      {warn && (
        <div className="hp-log-warn" role="dialog" aria-labelledby="hp-log-warn-title">
          <b id="hp-log-warn-title">{t("hp.log.exportTitle")}</b>
          <p>{t("hp.log.exportWarning")}</p>
          <div>
            <button type="button" onClick={() => setWarn(false)}>{t("hp.log.cancel")}</button>
            <button type="button" className="on" onClick={download}>{t("hp.log.exportGo")}</button>
          </div>
        </div>
      )}
    </div>
  );
}

function LogLine({ row, typeLabel, expanded, picked, onToggle, onPick }: { row: LogRow; typeLabel: string; expanded: boolean; picked: boolean; onToggle: () => void; onPick: () => void }) {
  return (
    <div className={`hp-log-row${row.live ? " live" : ""}${row.parentCallId ? " nested" : ""}`} data-testid={row.parentCallId ? "her-log-nested" : undefined}>
      <input type="checkbox" checked={picked} aria-label={row.summary} onChange={onPick} />
      <button type="button" className="hp-log-main" aria-expanded={expanded} onClick={onToggle}>
        <span className="hp-log-meta">
          <span>{row.seq > 0 ? row.seq : "—"}</span>
          <span>{when(row.ts)}</span>
          <i>{typeLabel}</i>
          <span className="hp-log-sid">{row.sessionId}</span>
        </span>
        <span className="hp-log-sum">{row.summary || "…"}</span>
        {expanded && row.body && <pre className="hp-log-body">{row.body}</pre>}
      </button>
    </div>
  );
}

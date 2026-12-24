import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Markdown } from "../session/Markdown";
import { EnvironmentBadge, Icon } from "../icons";
import { errorText } from "../store";
import { liveReflectionAPI, type ReflectionAPI, type ReflectionEnv, type ReflectionEvent } from "./reflectionApi";
import "./reflection.css";

type Phase = "scope" | "run" | "report";
type ReportView = "markdown" | "html" | "structured";

function copyText(text: string) {
  void navigator.clipboard.writeText(text);
}

function splitSuggestions(md: string): string[] {
  const blocks = md.split(/\n(?=## )/);
  const hit = blocks.find((b) => /suggestion|建议|改善|Vorschlag|제안/i.test(b.split("\n")[0] ?? ""));
  if (!hit) return [];
  return hit
    .split("\n")
    .map((l) => l.replace(/^\s*(?:\d+\.|[-*])\s+/, "").trim())
    .filter((l) => l && !l.startsWith("#"));
}

function htmlPreview(md: string): string {
  // 预览用：标题、加粗和列表收成简单 HTML。真正的文档仍走 Markdown 渲染。
  return md
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>")
    .replace(/^### (.*)$/gm, "<h3>$1</h3>")
    .replace(/^## (.*)$/gm, "<h2>$1</h2>")
    .replace(/^# (.*)$/gm, "<h1>$1</h1>")
    .replace(/^(?:-|\d+\.) (.*)$/gm, "<li>$1</li>")
    .replace(/\n/g, "<br/>");
}

/** Her 对话反思：选环境与时间，看只读 agent 执行流，复制优化报告。 */
export function ReflectionPage({ onBack, onClose, api = liveReflectionAPI }: { onBack: () => void; onClose: () => void; api?: ReflectionAPI }) {
  const { t } = useTranslation("her");
  const [envs, setEnvs] = useState<ReflectionEnv[]>([]);
  const [allEnvs, setAllEnvs] = useState(true);
  const [picked, setPicked] = useState<Record<string, boolean>>({});
  const [timeMode, setTimeMode] = useState<"sinceLast" | "sinceDate">("sinceLast");
  const [since, setSince] = useState(() => new Date(Date.now() - 7 * 86400000).toISOString().slice(0, 10));
  const [phase, setPhase] = useState<Phase>("scope");
  const [events, setEvents] = useState<ReflectionEvent[]>([]);
  const [report, setReport] = useState("");
  const [view, setView] = useState<ReportView>("markdown");
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState("");
  const runId = useRef("");
  const abort = useRef<AbortController | null>(null);

  useEffect(() => {
    void api.scope().then(setEnvs).catch((e) => setError(errorText(e)));
  }, [api]);

  useEffect(() => () => {
    abort.current?.abort();
    if (runId.current) void api.stop(runId.current);
  }, [api]);

  const selectedIds = useMemo(() => (allEnvs ? envs.map((e) => e.machineId) : envs.filter((e) => picked[e.machineId]).map((e) => e.machineId)), [allEnvs, envs, picked]);

  const markCopied = (id: string) => {
    setCopied(id);
    window.setTimeout(() => setCopied(""), 1200);
  };

  const start = async () => {
    setError("");
    setBusy(true);
    setEvents([]);
    setReport("");
    setPhase("run");
    try {
      const id = await api.start({
        machineIds: allEnvs ? [] : selectedIds,
        timeMode,
        since: timeMode === "sinceDate" ? new Date(`${since}T00:00:00`) : undefined,
      });
      runId.current = id;
      abort.current?.abort();
      const ctl = new AbortController();
      abort.current = ctl;
      await api.watch(id, ctl.signal, (ev) => {
        setEvents((prev) => [...prev, ev]);
        if (ev.kind === "report" && ev.reportMarkdown) {
          setReport(ev.reportMarkdown);
          setPhase("report");
          setBusy(false);
        }
        if (ev.kind === "error") {
          setError(ev.text);
          setBusy(false);
        }
      });
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const sendFollow = async () => {
    const text = draft.trim();
    if (!text || !runId.current) return;
    setDraft("");
    setBusy(true);
    try {
      await api.send(runId.current, text);
    } catch (e) {
      setError(errorText(e));
    }
  };

  const suggestions = splitSuggestions(report);

  return (
    <div className="href" data-testid="her-reflection">
      <div className="her-head href-top drag">
        <button className="tb" title={t("routines.back")} aria-label={t("routines.back")} onClick={onBack}>
          <Icon name="chevL" />
        </button>
        <b>{t("reflect.title")}</b>
        <span className="href-note">{t("reflect.readOnly")}</span>
        <button className="tb" title={t("panel.close")} aria-label={t("panel.close")} onClick={onClose}>
          <Icon name="x" />
        </button>
      </div>

      {phase === "scope" && (
        <div className="href-body" data-testid="her-reflection-scope">
          <section className="href-card">
            <h2>{t("reflect.envs")}</h2>
            <label className="href-check">
              <input type="checkbox" checked={allEnvs} data-testid="her-reflection-all-envs" onChange={(e) => setAllEnvs(e.target.checked)} />
              {t("reflect.allEnvs")}
            </label>
            <ul className="href-envs">
              {envs.map((env) => (
                <li key={env.machineId}>
                  <label className="href-check">
                    <input
                      type="checkbox"
                      data-testid={`her-reflection-env-${env.machineId}`}
                      disabled={allEnvs}
                      checked={allEnvs || !!picked[env.machineId]}
                      onChange={(e) => setPicked((p) => ({ ...p, [env.machineId]: e.target.checked }))}
                    />
                    <EnvironmentBadge machine={{ machineName: env.machineName, local: env.local, online: env.online }} size="sm" />
                    <span>{env.machineName}</span>
                    <em>{env.lastScanAt ? t("reflect.lastScan", { time: env.lastScanAt.toLocaleString() }) : t("reflect.neverScanned")}</em>
                  </label>
                </li>
              ))}
            </ul>
          </section>
          <section className="href-card">
            <h2>{t("reflect.time")}</h2>
            <label className="href-check">
              <input type="radio" name="href-time" checked={timeMode === "sinceLast"} data-testid="her-reflection-since-last" onChange={() => setTimeMode("sinceLast")} />
              {t("reflect.sinceLast")}
            </label>
            <label className="href-check">
              <input type="radio" name="href-time" checked={timeMode === "sinceDate"} data-testid="her-reflection-since-date" onChange={() => setTimeMode("sinceDate")} />
              {t("reflect.sinceDate")}
            </label>
            {timeMode === "sinceDate" && (
              <input className="href-date" type="date" value={since} data-testid="her-reflection-date" onChange={(e) => setSince(e.target.value)} />
            )}
            <div className="href-presets">
              {[7, 30].map((d) => (
                <button
                  key={d}
                  type="button"
                  className="btn"
                  onClick={() => {
                    setTimeMode("sinceDate");
                    setSince(new Date(Date.now() - d * 86400000).toISOString().slice(0, 10));
                  }}
                >
                  {t("reflect.lastDays", { count: d })}
                </button>
              ))}
            </div>
          </section>
          {error && <p className="href-err">{error}</p>}
          <button className="btn primary" data-testid="her-reflection-start" disabled={selectedIds.length === 0 || busy} onClick={() => void start()}>
            {t("reflect.start")}
          </button>
        </div>
      )}

      {phase !== "scope" && (
        <div className="href-run">
          <div className="href-stream" data-testid="her-reflection-stream" role="log">
            {events.map((ev, i) => (
              <div key={i} className={`href-ev href-${ev.kind}`}>
                <span className="href-k">{ev.kind === "tool" ? `${ev.toolName || "tool"} · ${ev.toolStatus}` : ev.kind}</span>
                <span>{ev.kind === "report" ? t("reflect.reportReady") : ev.text}</span>
              </div>
            ))}
            {busy && <div className="href-ev href-progress">{t("reflect.running")}</div>}
          </div>
          {phase === "report" && report && (
            <div className="href-report" data-testid="her-reflection-report">
              <div className="href-report-bar">
                <div className="href-views">
                  {(["markdown", "html", "structured"] as ReportView[]).map((v) => (
                    <button key={v} type="button" className={view === v ? "on" : ""} data-testid={`her-reflection-view-${v}`} onClick={() => setView(v)}>
                      {t(`reflect.view.${v}`)}
                    </button>
                  ))}
                </div>
                <button
                  type="button"
                  className="btn"
                  data-testid="her-reflection-copy-all"
                  onClick={() => {
                    copyText(report);
                    markCopied("all");
                  }}
                >
                  <Icon name="copy" />
                  {copied === "all" ? t("reflect.copied") : t("reflect.copyAll")}
                </button>
              </div>
              {view === "markdown" && (
                <div className="href-md" data-testid="her-reflection-md">
                  <Markdown text={report} mode="document" />
                </div>
              )}
              {view === "html" && <div className="href-html" data-testid="her-reflection-html" dangerouslySetInnerHTML={{ __html: htmlPreview(report) }} />}
              {view === "structured" && (
                <div className="href-struct" data-testid="her-reflection-struct">
                  {suggestions.map((item, i) => (
                    <div key={i} className="href-sug">
                      <p>{item}</p>
                      <button
                        type="button"
                        className="btn"
                        data-testid={`her-reflection-copy-item-${i}`}
                        onClick={() => {
                          copyText(item);
                          markCopied(`i${i}`);
                        }}
                      >
                        {copied === `i${i}` ? t("reflect.copied") : t("reflect.copyItem")}
                      </button>
                    </div>
                  ))}
                  {suggestions.length === 0 && <Markdown text={report} mode="document" />}
                </div>
              )}
            </div>
          )}
          <form
            className="href-follow"
            data-testid="her-reflection-follow"
            onSubmit={(e) => {
              e.preventDefault();
              void sendFollow();
            }}
          >
            <input value={draft} onChange={(e) => setDraft(e.target.value)} placeholder={t("reflect.followHint")} data-testid="her-reflection-follow-input" />
            <button className="btn primary" type="submit" data-testid="her-reflection-follow-send" disabled={!draft.trim()}>
              {t("reflect.followSend")}
            </button>
          </form>
          {error && <p className="href-err">{error}</p>}
        </div>
      )}
    </div>
  );
}

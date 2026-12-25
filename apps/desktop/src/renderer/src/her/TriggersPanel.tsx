import { useCallback, useEffect, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { intervalText, parseInterval, TRIGGER_INTERVAL_PRESETS, triggerGroups } from "@hermesh/her-client";
import type { BotSummary, RoutineRunInfo, TriggerDetail, TriggerMode, TriggerSummary } from "@hermesh/her-protocol";
import { Icon } from "../icons";
import { herAnswers } from "../skew";
import { useNow, useStore } from "../store";
import { useHer, type TriggersRoute } from "./context";
import { momentText } from "./format";

/** 一页运行记录。 */
const PAGE = 20;

/**
 * 触发任务：与定时任务并列的独立面板。列表、新建/编辑、一次检查的记录。
 * 定时任务面板保持原样，这里不复用它的路由。
 */
export function TriggersPanel({ bot, route, onBack, onClose }: {
  bot: BotSummary;
  route: TriggersRoute;
  onBack: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation("her");
  const her = useHer();
  const { call, setPanel } = her;
  const older = herAnswers(her.machine, "bots/triggers") === false;
  const [triggers, setTriggers] = useState<TriggerSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const go = useCallback((next: TriggersRoute) => setPanel({ kind: "triggers", route: next }), [setPanel]);
  const reload = useCallback(() => {
    if (older) return;
    call("bots/triggers", { bot_id: bot.id }).then(
      (r) => {
        setTriggers(r.triggers);
        setError(r.error ?? null);
      },
      (err) => setError(err instanceof Error ? err.message : String(err)),
    );
  }, [bot.id, call, older]);
  useEffect(() => {
    reload();
    const tick = window.setInterval(reload, 4000);
    return () => window.clearInterval(tick);
  }, [reload]);
  const trigger = triggers?.find((row) => row.id === route.trigger);
  const missing = Boolean(route.trigger && triggers && !trigger && !route.run && route.trigger !== "new");
  useEffect(() => {
    if (missing) go({});
  }, [missing, go]);
  const close = (
    <button className="tb" title={t("panel.close")} aria-label={t("panel.close")} onClick={onClose}>
      <Icon name="x" />
    </button>
  );
  if (older) {
    return (
      <Shell title={t("triggers.title")} back={onBack} close={close}>
        <div className="rtn-empty">
          <b>{t("triggers.needsUpdate")}</b>
        </div>
      </Shell>
    );
  }
  if (route.trigger === "new" || route.edit) {
    return (
      <Shell title={route.edit ? t("triggers.edit") : t("triggers.new")} back={() => go(route.edit ? { trigger: route.edit } : {})} close={close}>
        <TriggerForm bot={bot} id={route.edit} onSaved={(id) => { reload(); go({ trigger: id }); }} />
      </Shell>
    );
  }
  if (route.trigger && route.run) {
    return (
      <Shell title={t("triggers.run.title")} back={() => go(trigger ? { trigger: trigger.id } : {})} close={close}>
        <RunPage bot={bot} triggerId={route.trigger} id={route.run} />
      </Shell>
    );
  }
  if (trigger) {
    return (
      <Shell
        title={trigger.name}
        back={() => go({})}
        close={close}
        action={
          <button className="tb" title={t("triggers.edit")} aria-label={t("triggers.edit")} onClick={() => go({ trigger: trigger.id, edit: trigger.id })}>
            <Icon name="edit" />
          </button>
        }
      >
        <TriggerPage bot={bot} trigger={trigger} onOpenRun={(run) => go({ trigger: trigger.id, run })} onChanged={reload} />
      </Shell>
    );
  }
  return (
    <Shell
      title={t("triggers.title")}
      back={onBack}
      close={close}
      action={
        <button className="tb" title={t("triggers.new")} aria-label={t("triggers.new")} data-testid="trigger-new" onClick={() => go({ trigger: "new" })}>
          <Icon name="plus" />
        </button>
      }
    >
      <ListPage bot={bot} triggers={triggers ?? []} error={error} loading={triggers === null} onOpen={(id) => go({ trigger: id })} onCreate={() => go({ trigger: "new" })} />
    </Shell>
  );
}

function Shell({ title, back, action, close, children }: { title: string; back?: () => void; action?: ReactNode; close: ReactNode; children: ReactNode }) {
  const { t } = useTranslation("her");
  return (
    <aside className="her-panel rtn" aria-label={t("triggers.title")}>
      <div className={`her-panel-top drag rtn-top ${back ? "rtn-sub" : ""}`}>
        {back && (
          <button className="tb" title={t("triggers.back")} aria-label={t("triggers.back")} onClick={back}>
            <Icon name="chevL" />
          </button>
        )}
        <span className="rtn-tt">{title}</span>
        {action}
        {close}
      </div>
      <div className="her-panel-body">{children}</div>
    </aside>
  );
}

function ListPage({ bot, triggers, error, loading, onOpen, onCreate }: { bot: BotSummary; triggers: TriggerSummary[]; error: string | null; loading: boolean; onOpen: (id: string) => void; onCreate: () => void }) {
  const { t } = useTranslation("her");
  const her = useHer();
  if (error) {
    return (
      <div className="rtn-empty">
        <b>{t("triggers.unavailable")}</b>
        {error}
      </div>
    );
  }
  if (loading) return <div className="rtn-empty">{t("triggers.loading")}</div>;
  if (triggers.length === 0) {
    return (
      <div className="rtn-empty">
        <b>{t("triggers.empty.title")}</b>
        {t("triggers.empty.body")}
        <br />
        <button className="btn" data-testid="trigger-new-empty" onClick={onCreate}>
          <Icon name="plus" />
          {t("triggers.new")}
        </button>
      </div>
    );
  }
  const { active, paused } = triggerGroups(triggers);
  const group = (title: string | null, rows: TriggerSummary[]) =>
    rows.length > 0 && (
      <section>
        {title && <h3 className="fhead">{title}</h3>}
        <div className="rtn-rows">
          {rows.map((row) => (
            <TriggerRow key={row.id} bot={bot} trigger={row} onOpen={() => onOpen(row.id)} />
          ))}
        </div>
      </section>
    );
  return (
    <div className="form">
      {group(null, active)}
      {group(t("triggers.paused"), paused)}
      <p className="set-note">{t("triggers.note", { name: her.machine.machineName })}</p>
    </div>
  );
}

function TriggerRow({ bot, trigger, onOpen }: { bot: BotSummary; trigger: TriggerSummary; onOpen: () => void }) {
  const { t } = useTranslation("her");
  const her = useHer();
  const now = useNow(trigger.running ? 1000 : 60_000);
  const on = trigger.state === "active";
  const failed = !trigger.running && trigger.last_run?.outcome === "failed";
  return (
    <div className={`rtn-row ${on ? "" : "off"}`} role="button" tabIndex={0} onClick={onOpen} onKeyDown={(e) => e.key === "Enter" && onOpen()}>
      <div className="rtn-t">
        <div className="rtn-n">{trigger.name}</div>
        {trigger.running ? (
          <div className="rtn-d">
            <span className="shimmer">{t("triggers.running")}</span>
          </div>
        ) : failed && trigger.last_run ? (
          <div className="rtn-d warn">
            <i className="hp-dot" aria-hidden="true" />
            <span>{t("triggers.lastFailed", { time: momentText(new Date(trigger.last_run.started), now) })}</span>
          </div>
        ) : trigger.next_check ? (
          <div className="rtn-d">{t("triggers.whenNext", { when: trigger.when, time: momentText(new Date(trigger.next_check), now) })}</div>
        ) : (
          <div className="rtn-d">{trigger.when}</div>
        )}
      </div>
      <button
        className={`sw ${on ? "on" : ""}`}
        role="switch"
        aria-checked={on}
        aria-label={t("triggers.enabled")}
        onClick={(e) => {
          e.stopPropagation();
          void her.run(() => her.call("bots/trigger_set_enabled", { bot_id: bot.id, trigger_id: trigger.id, enabled: !on }));
        }}
      />
    </div>
  );
}

function TriggerPage({ bot, trigger, onOpenRun, onChanged }: { bot: BotSummary; trigger: TriggerSummary; onOpenRun: (run: string) => void; onChanged: () => void }) {
  const { t } = useTranslation("her");
  const st = useStore();
  const her = useHer();
  const { call } = her;
  const [detail, setDetail] = useState<TriggerDetail | null>(null);
  const [runs, setRuns] = useState<RoutineRunInfo[] | null>(null);
  const [more, setMore] = useState(false);
  const ask = { bot_id: bot.id, trigger_id: trigger.id };
  useEffect(() => {
    let gone = false;
    const q = { bot_id: bot.id, trigger_id: trigger.id };
    call("bots/trigger", q).then((r) => gone || setDetail(r.trigger), () => {});
    call("bots/trigger_runs", { ...q, limit: PAGE }).then(
      (r) => {
        if (gone) return;
        setRuns(r.runs);
        setMore(r.runs.length === PAGE);
      },
      () => {},
    );
    return () => {
      gone = true;
    };
  }, [bot.id, trigger.id, trigger.running, trigger.last_run?.started, call]);
  const earlier = () =>
    void her.run(async () => {
      const page = await her.call("bots/trigger_runs", { ...ask, limit: PAGE, before: runs?.at(-1)?.id });
      setRuns([...(runs ?? []), ...page.runs]);
      setMore(page.runs.length === PAGE);
    });
  const remove = () =>
    st.set({
      sheet: {
        kind: "confirm",
        title: t("triggers.delete.title", { name: trigger.name }),
        message: t("triggers.delete.message"),
        button: t("triggers.delete.button"),
        run: async () => void (await her.call("bots/trigger_delete", ask)),
        done: t("triggers.delete.done", { name: trigger.name }),
      },
    });
  return (
    <div className="form">
      <section>
        <div className="fgroup rtn-g">
          <div className="frow">
            <span className="fl">{t("triggers.enabled")}</span>
            <div className="fv">
              <button
                className={`sw ${trigger.state === "active" ? "on" : ""}`}
                role="switch"
                aria-checked={trigger.state === "active"}
                aria-label={t("triggers.enabled")}
                onClick={() => void her.run(() => her.call("bots/trigger_set_enabled", { ...ask, enabled: trigger.state !== "active" }), undefined).then(onChanged)}
              />
            </div>
          </div>
          <div className="frow">
            <span className="fl">{t("triggers.interval")}</span>
            <div className="fv">{detail ? intervalText(detail.interval_secs) : trigger.when}</div>
          </div>
          <div className="frow">
            <span className="fl">{t("triggers.mode")}</span>
            <div className="fv">{detail ? t(detail.mode === "direct" ? "triggers.direct" : "triggers.edge") : ""}</div>
          </div>
          <div className="frow">
            <span className="fl">{t("triggers.retries")}</span>
            <div className="fv">{detail?.retries ?? "—"}</div>
          </div>
        </div>
      </section>
      {detail && (
        <>
          <section>
            <h3 className="fhead">{t("triggers.script")}</h3>
            <pre className="rtn-prompt trg-script sel-text">{detail.script}</pre>
          </section>
          <section>
            <h3 className="fhead">{t("triggers.prompt")}</h3>
            <div className="rtn-prompt sel-text">{detail.prompt}</div>
          </section>
        </>
      )}
      <section className="rtn-acts">
        {trigger.running ? (
          <button className="btn" onClick={() => void her.run(() => her.call("bots/trigger_stop", ask)).then(onChanged)}>
            <Icon name="stop" />
            {t("triggers.stop")}
          </button>
        ) : (
          <button className="btn primary" data-testid="trigger-run-now" onClick={() => void her.run(() => her.call("bots/trigger_run_now", ask)).then(onChanged)}>
            <Icon name="play" />
            {t("triggers.runNow")}
          </button>
        )}
        <button className="btn" onClick={remove}>
          {t("triggers.delete.button")}
        </button>
        <p className="set-note">{t("triggers.runNowNote")}</p>
      </section>
      <section>
        <h3 className="fhead">{t("triggers.runs")}</h3>
        {runs && runs.length === 0 && <p className="set-note">{t("triggers.noRuns")}</p>}
        <div className="rtn-rows">
          {(runs ?? []).map((run) => (
            <button key={run.id} className="rtn-runrow" onClick={() => onOpenRun(run.id)}>
              <span className="rtn-rt">{run.started ? momentText(new Date(run.started), new Date()) : run.scheduled}</span>
              <span className={`rtn-res ${run.outcome === "failed" ? "warn" : ""}`}>{run.outcome ? t(`triggers.result.${run.outcome}`) : t("triggers.running")}</span>
            </button>
          ))}
        </div>
        {more && (
          <button className="btn rtn-more" onClick={earlier}>
            {t("triggers.earlier")}
          </button>
        )}
      </section>
    </div>
  );
}

function RunPage({ bot, triggerId, id }: { bot: BotSummary; triggerId: string; id: string }) {
  const { t } = useTranslation("her");
  const her = useHer();
  const { call } = her;
  const [found, setFound] = useState<{ run: RoutineRunInfo; trigger_name: string } | null>(null);
  useEffect(() => {
    call("bots/trigger_run", { bot_id: bot.id, trigger_id: triggerId, run_id: id }).then(setFound, () => {});
  }, [bot.id, triggerId, id, call]);
  if (!found) return <div className="rtn-empty">{t("triggers.loading")}</div>;
  const run = found.run;
  return (
    <div className="form">
      <section>
        <div className="fgroup rtn-g">
          <div className="frow">
            <span className="fl">{t("triggers.run.result")}</span>
            <div className="fv">{run.outcome ? t(`triggers.result.${run.outcome}`) : t("triggers.running")}</div>
          </div>
        </div>
      </section>
      {run.note && (
        <section>
          <h3 className="fhead">{t("triggers.run.note")}</h3>
          <div className="rtn-prompt sel-text">{run.note}</div>
        </section>
      )}
      {run.report && (
        <section>
          <h3 className="fhead">{t("triggers.run.report")}</h3>
          <div className="rtn-prompt sel-text">{run.report}</div>
        </section>
      )}
    </div>
  );
}

function TriggerForm({ bot, id, onSaved }: { bot: BotSummary; id?: string; onSaved: (id: string) => void }) {
  const { t } = useTranslation("her");
  const her = useHer();
  const { call } = her;
  const [name, setName] = useState("");
  const [prompt, setPrompt] = useState("");
  const [script, setScript] = useState("exit 1");
  const [interval, setIntervalSecs] = useState(60);
  const [custom, setCustom] = useState("");
  const [mode, setMode] = useState<TriggerMode>("edge");
  const [retries, setRetries] = useState(2);
  const [busy, setBusy] = useState(false);
  const [bad, setBad] = useState<string | null>(null);
  useEffect(() => {
    if (!id) return;
    call("bots/trigger", { bot_id: bot.id, trigger_id: id }).then((r) => {
      setName(r.trigger.summary.name);
      setPrompt(r.trigger.prompt);
      setScript(r.trigger.script);
      setIntervalSecs(r.trigger.interval_secs);
      setMode(r.trigger.mode);
      setRetries(r.trigger.retries);
    }, () => {});
  }, [id, bot.id, call]);
  const save = () => {
    const secs = custom.trim() ? parseInterval(custom) : interval;
    if (!name.trim() || !prompt.trim() || !script.trim() || secs == null) {
      setBad(t("triggers.invalid"));
      return;
    }
    setBusy(true);
    setBad(null);
    const body = { bot_id: bot.id, name: name.trim(), prompt: prompt.trim(), script, interval_secs: secs, mode, retries };
    const work = id
      ? call("bots/trigger_update", { ...body, trigger_id: id }).then((r) => r.trigger.summary.id)
      : call("bots/trigger_create", body).then((r) => r.trigger.summary.id);
    void work.then(onSaved, (err) => setBad(err instanceof Error ? err.message : String(err))).finally(() => setBusy(false));
  };
  return (
    <div className="form trg-form" data-testid="trigger-form">
      <section>
        <div className="fgroup rtn-g">
          <label className="frow">
            <span className="fl">{t("triggers.name")}</span>
            <div className="fv left">
              <input className="field" data-testid="trigger-name" value={name} onChange={(e) => setName(e.target.value)} />
            </div>
          </label>
          <div className="frow trg-stack">
            <span className="fl">{t("triggers.interval")}</span>
            <div className="fv left trg-presets">
              {TRIGGER_INTERVAL_PRESETS.map((secs) => (
                <button key={secs} type="button" className={`btn ${!custom && interval === secs ? "primary" : ""}`} onClick={() => { setIntervalSecs(secs); setCustom(""); }}>
                  {intervalText(secs)}
                </button>
              ))}
              <input className="field trg-custom" data-testid="trigger-interval" placeholder={t("triggers.intervalCustom")} value={custom} onChange={(e) => setCustom(e.target.value)} />
            </div>
          </div>
          <div className="frow trg-stack">
            <span className="fl">{t("triggers.mode")}</span>
            <div className="fv left trg-modes">
              <button type="button" className={`btn ${mode === "edge" ? "primary" : ""}`} data-testid="trigger-mode-edge" onClick={() => setMode("edge")}>
                {t("triggers.edge")}
              </button>
              <button type="button" className={`btn ${mode === "direct" ? "primary" : ""}`} data-testid="trigger-mode-direct" onClick={() => setMode("direct")}>
                {t("triggers.direct")}
              </button>
            </div>
            <p className="set-note">{mode === "edge" ? t("triggers.edgeHint") : t("triggers.directHint")}</p>
          </div>
          <div className="frow trg-stack">
            <span className="fl">{t("triggers.retries")}</span>
            <div className="fv left">
              <input className="field trg-retries" data-testid="trigger-retries" type="number" min={0} max={10} value={retries} onChange={(e) => setRetries(Math.max(0, Math.min(10, Number(e.target.value) || 0)))} />
            </div>
            <p className="set-note">{t("triggers.retriesHint")}</p>
          </div>
        </div>
      </section>
      <section>
        <h3 className="fhead">{t("triggers.script")}</h3>
        <textarea className="field trg-area" data-testid="trigger-script" rows={5} value={script} onChange={(e) => setScript(e.target.value)} />
        <p className="set-note">{t("triggers.scriptHint")}</p>
      </section>
      <section>
        <h3 className="fhead">{t("triggers.prompt")}</h3>
        <textarea className="field trg-area" data-testid="trigger-prompt" rows={4} value={prompt} onChange={(e) => setPrompt(e.target.value)} />
      </section>
      {bad && <p className="rtn-d warn">{bad}</p>}
      <section className="rtn-acts">
        <button className="btn primary" data-testid="trigger-save" disabled={busy} onClick={save}>
          {t("triggers.save")}
        </button>
      </section>
    </div>
  );
}

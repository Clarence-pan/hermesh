import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { sessions } from "../api";
import { Icon } from "../icons";

/** 设置页上编辑的一个模型槽。密钥只记环境变量名。 */
type SlotDraft = { provider: string; baseUrl: string; apiKeyEnv: string; model: string; leavesMachine: boolean; refused: boolean };

type Draft = {
  mode: string;
  threshold: string;
  attemptTimeoutMs: string;
  maxRetries: string;
  budgetMs: string;
  failoverThreshold: string;
  failoverCooldownSecs: string;
  extraBranches: string;
  allowPrefixes: string;
  judge: SlotDraft[];
  summarizer: SlotDraft[];
  killedByEnv: boolean;
  shadowCount: number;
  shadowDangerous: number;
  configPath: string;
};

const JUDGE_PROVIDERS = ["typesafe", "openrouter", "systemone", "bailian"];
const SUMMARY_PROVIDERS = ["openai-compatible"];
const LOCKED = ["main", "master"];

const emptySlot = (provider = "typesafe"): SlotDraft => ({ provider, baseUrl: "", apiKeyEnv: "", model: "", leavesMachine: false, refused: false });

function keyHint(provider: string): string {
  if (provider === "bailian") return "DASHSCOPE_API_KEY";
  if (provider === "openrouter") return "OPENROUTER_API_KEY";
  return "TYPESAFE_API_KEY";
}

function providerChoices(chain: "judge" | "summarizer", current: string): string[] {
  const list = chain === "summarizer" ? SUMMARY_PROVIDERS : JUDGE_PROVIDERS;
  return current && !list.includes(current) ? [...list, current] : list;
}

function modelHint(provider: string): string {
  if (provider === "bailian") return "decision-model";
  if (provider === "typesafe") return "jev-1.16.0";
  if (provider === "openrouter") return "typesafe/jev-1.16";
  return "";
}

function move<T>(list: T[], from: number, to: number): T[] {
  const next = list.slice();
  const [row] = next.splice(from, 1);
  next.splice(to, 0, row!);
  return next;
}

function num(raw: string, fallback: number): number {
  const n = Number(raw);
  return Number.isFinite(n) ? n : fallback;
}

/**
 * 自动审批设置。写的是 hermeshd 的配置文件，不是另一份桌面偏好。
 * HERMESH_AUTO_APPROVAL=off 会盖过文件，但文件里的模式仍保留。
 */
export function AutoApprovalSection() {
  const { t } = useTranslation("settings");
  const [draft, setDraft] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  const [dragging, setDragging] = useState<{ chain: "judge" | "summarizer"; index: number } | null>(null);

  useEffect(() => {
    let live = true;
    sessions.getAutoApproval({}).then((s) => {
      if (!live) return;
      const extra = (s.protectedBranches ?? []).filter((b) => !LOCKED.includes(b));
      setDraft({
        mode: s.mode || "off",
        threshold: String(s.threshold || 0.9),
        attemptTimeoutMs: String(s.attemptTimeoutMs || 1500),
        maxRetries: String(s.maxRetries ?? 2),
        budgetMs: String(s.budgetMs || 8000),
        failoverThreshold: String(s.failoverThreshold || 3),
        failoverCooldownSecs: String(s.failoverCooldownSecs || 3600),
        extraBranches: extra.join(", "),
        allowPrefixes: (s.allowPrefixes ?? []).join("\n"),
        judge: (s.judge ?? []).map(slotOf),
        summarizer: (s.summarizer ?? []).map(slotOf),
        killedByEnv: s.killedByEnv,
        shadowCount: s.shadowCount,
        shadowDangerous: s.shadowDangerous,
        configPath: s.configPath,
      });
    }).catch((e: unknown) => {
      if (live) setErr(e instanceof Error ? e.message : String(e));
    });
    return () => { live = false; };
  }, []);

  const save = async (next: Draft) => {
    setDraft(next);
    setErr("");
    const extra = next.extraBranches.split(/[,\s]+/).map((s) => s.trim()).filter((s) => s && !LOCKED.includes(s));
    try {
      const saved = await sessions.setAutoApproval({
        settings: {
          mode: next.mode,
          threshold: num(next.threshold, 0.9),
          attemptTimeoutMs: num(next.attemptTimeoutMs, 1500),
          maxRetries: num(next.maxRetries, 2),
          budgetMs: num(next.budgetMs, 8000),
          failoverThreshold: num(next.failoverThreshold, 3),
          failoverCooldownSecs: num(next.failoverCooldownSecs, 3600),
          protectedBranches: [...LOCKED, ...extra],
          allowPrefixes: next.allowPrefixes.split("\n").map((s) => s.trim()).filter(Boolean),
          judge: next.judge.map(slotOut),
          summarizer: next.summarizer.map(slotOut),
        },
      });
      setDraft({
        ...next,
        mode: saved.mode || next.mode,
        threshold: String(saved.threshold || next.threshold),
        killedByEnv: saved.killedByEnv,
        shadowCount: saved.shadowCount,
        shadowDangerous: saved.shadowDangerous,
        configPath: saved.configPath || next.configPath,
        judge: (saved.judge ?? []).map(slotOf),
        summarizer: (saved.summarizer ?? []).map(slotOf),
      });
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  if (!draft) {
    return (
      <section>
        <h2 className="fhead">{t("autoApproval.title")}</h2>
        <p className="set-note">{err || t("autoApproval.loading")}</p>
      </section>
    );
  }

  const patch = (part: Partial<Draft>) => { void save({ ...draft, ...part }); };
  const chain = (which: "judge" | "summarizer", rows: SlotDraft[]) => {
    const setRows = (next: SlotDraft[]) => { void save({ ...draft, [which]: next }); };
    return (
      <div className="fgroup">
        {rows.map((row, i) => (
          <div
            key={`${which}-${i}`}
            className={`hp-fb-card ${dragging?.chain === which && dragging.index === i ? "drag" : ""}`}
            onDragOver={(e) => e.preventDefault()}
            onDrop={() => {
              if (dragging && dragging.chain === which && dragging.index !== i) setRows(move(rows, dragging.index, i));
              setDragging(null);
            }}
          >
            <div className="frow hp-fb">
              <span className="hp-grip" draggable aria-hidden="true" onDragStart={() => setDragging({ chain: which, index: i })} onDragEnd={() => setDragging(null)}>
                <Icon name="menu" />
              </span>
              <span className="ft"><span className="fn">{t("autoApproval.slotN", { n: i + 1 })}</span></span>
              <button className="btn" type="button" aria-label={t("autoApproval.remove")} onClick={() => setRows(rows.filter((_, j) => j !== i))}>
                <Icon name="trash" />
              </button>
            </div>
            <label className="frow">
              <span className="ft">{t("autoApproval.provider")}</span>
              <select value={row.provider} onChange={(e) => setRows(rows.map((r, j) => j === i ? { ...r, provider: e.target.value } : r))}>
                {providerChoices(which, row.provider).map((p) => <option key={p} value={p}>{p}</option>)}
              </select>
            </label>
            <label className="frow">
              <span className="ft">{t("autoApproval.model")}</span>
              <input value={row.model} placeholder={modelHint(row.provider)} onChange={(e) => setRows(rows.map((r, j) => j === i ? { ...r, model: e.target.value } : r))} />
            </label>
            <label className="frow">
              <span className="ft">{t("autoApproval.baseUrl")}</span>
              <input value={row.baseUrl} placeholder={row.provider === "bailian" ? "https://<WorkspaceId>.cn-beijing.maas.aliyuncs.com" : t("autoApproval.baseUrlHint")} onChange={(e) => setRows(rows.map((r, j) => j === i ? { ...r, baseUrl: e.target.value } : r))} />
            </label>
            <label className="frow">
              <span className="ft">{t("autoApproval.keyEnv")}</span>
              <input value={row.apiKeyEnv} placeholder={keyHint(row.provider)} onChange={(e) => setRows(rows.map((r, j) => j === i ? { ...r, apiKeyEnv: e.target.value } : r))} />
            </label>
            {row.leavesMachine && <p className="set-note warn">{t("autoApproval.leaves")}</p>}
            {row.refused && <p className="set-note warn">{t("autoApproval.refused")}</p>}
          </div>
        ))}
        <button className="frow bpn-go" type="button" onClick={() => setRows([...rows, emptySlot(which === "summarizer" ? "openai-compatible" : "typesafe")])}>{t("autoApproval.add")}</button>
      </div>
    );
  };

  return (
    <section>
      <h2 className="fhead">{t("autoApproval.title")}</h2>
      <p className="set-note">{t("autoApproval.fileNote", { path: draft.configPath || t("autoApproval.defaultPath") })}</p>
      {draft.killedByEnv && <p className="set-note warn">{t("autoApproval.killed")}</p>}
      <div className="fgroup">
        <div className="frow" role="radiogroup" aria-label={t("autoApproval.title")}>
          {(["off", "shadow", "enforce"] as const).map((mode) => (
            <label key={mode} className="ft">
              <input type="radio" name="auto-approval-mode" checked={draft.mode === mode} onChange={() => patch({ mode })} />
              {" "}{t(`autoApproval.mode.${mode}`)}
            </label>
          ))}
        </div>
        <p className="set-note">{t(draft.mode === "shadow" ? "autoApproval.modeNote.shadow" : draft.mode === "enforce" ? "autoApproval.modeNote.enforce" : "autoApproval.modeNote.off")}</p>
        <label className="frow">
          <span className="ft">{t("autoApproval.threshold")}</span>
          <input value={draft.threshold} onChange={(e) => setDraft({ ...draft, threshold: e.target.value })} onBlur={(e) => patch({ threshold: e.target.value })} />
        </label>
        <p className="set-note">{t("autoApproval.thresholdNote")}</p>
        <label className="frow">
          <span className="ft">{t("autoApproval.timeout")}</span>
          <input value={draft.attemptTimeoutMs} onChange={(e) => setDraft({ ...draft, attemptTimeoutMs: e.target.value })} onBlur={(e) => patch({ attemptTimeoutMs: e.target.value })} />
        </label>
        <label className="frow">
          <span className="ft">{t("autoApproval.retries")}</span>
          <input value={draft.maxRetries} onChange={(e) => setDraft({ ...draft, maxRetries: e.target.value })} onBlur={(e) => patch({ maxRetries: e.target.value })} />
        </label>
        <label className="frow">
          <span className="ft">{t("autoApproval.budget")}</span>
          <input value={draft.budgetMs} onChange={(e) => setDraft({ ...draft, budgetMs: e.target.value })} onBlur={(e) => patch({ budgetMs: e.target.value })} />
        </label>
        <label className="frow">
          <span className="ft">{t("autoApproval.failover")}</span>
          <input value={draft.failoverThreshold} onChange={(e) => setDraft({ ...draft, failoverThreshold: e.target.value })} onBlur={(e) => patch({ failoverThreshold: e.target.value })} />
        </label>
        <label className="frow">
          <span className="ft">{t("autoApproval.cooldown")}</span>
          <input value={draft.failoverCooldownSecs} onChange={(e) => setDraft({ ...draft, failoverCooldownSecs: e.target.value })} onBlur={(e) => patch({ failoverCooldownSecs: e.target.value })} />
        </label>
        <label className="frow">
          <span className="ft">{t("autoApproval.branches")}</span>
          <input value={draft.extraBranches} placeholder={t("autoApproval.branchesHint")} onChange={(e) => setDraft({ ...draft, extraBranches: e.target.value })} onBlur={(e) => patch({ extraBranches: e.target.value })} />
        </label>
        <p className="set-note">{t("autoApproval.branchesNote")}</p>
        <label className="frow">
          <span className="ft">{t("autoApproval.prefixes")}</span>
          <textarea value={draft.allowPrefixes} rows={3} onChange={(e) => setDraft({ ...draft, allowPrefixes: e.target.value })} onBlur={(e) => patch({ allowPrefixes: e.target.value })} />
        </label>
      </div>
      <h3 className="fhead">{t("autoApproval.judge")}</h3>
      {chain("judge", draft.judge)}
      <h3 className="fhead">{t("autoApproval.summarizer")}</h3>
      {chain("summarizer", draft.summarizer)}
      <p className="set-note">{t("autoApproval.shadowCount", { n: draft.shadowCount, dangerous: draft.shadowDangerous })}</p>
      {err && <p className="set-note warn">{err}</p>}
    </section>
  );
}

function slotOf(s: { provider: string; baseUrl: string; apiKeyEnv: string; model: string; leavesMachine: boolean; refused: boolean }): SlotDraft {
  return { provider: s.provider || "typesafe", baseUrl: s.baseUrl, apiKeyEnv: s.apiKeyEnv, model: s.model, leavesMachine: s.leavesMachine, refused: s.refused };
}

function slotOut(s: SlotDraft) {
  return { provider: s.provider, baseUrl: s.baseUrl, apiKeyEnv: s.apiKeyEnv, model: s.model };
}

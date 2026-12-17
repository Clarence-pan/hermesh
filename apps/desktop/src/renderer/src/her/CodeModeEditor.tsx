import { useTranslation } from "react-i18next";
import type { SessionView } from "@hermesh/her-client";
import type { SendOp } from "./Approval";
import { useHer } from "./context";
import { menuModels, modelTitle } from "./format";

/** 和 her-protocol 的 CODE_MAX_CALLS_WARN / HARD 一致。超过警告线仍可保存，硬上限由内核夹住。 */
const CALLS_WARN = 100;
const CALLS_HARD = 1000;

/**
 * 代码编排：总闸默认关，模型要逐个勾选，没有预勾。
 * 超时只展示，和 bash 用同一对默认/上限。
 */
export function CodeModeEditor({ view, op }: { view: SessionView; op: SendOp }) {
  const { t } = useTranslation("her");
  const her = useHer();
  const code = view.info.code;
  const enabled = code?.enabled ?? false;
  const maxCalls = code?.max_calls && code.max_calls > 0 ? code.max_calls : 10;
  const selected = code?.models ?? [];
  const timeout = code?.timeout_secs || 120;
  const timeoutMax = code?.timeout_max_secs || 600;
  const models = her.env.models;
  const menu = menuModels(models, view.info.model);
  const extra = selected.filter((id) => !menu.some((m) => m.id === id)).map((id) => ({ id, name: modelTitle(id, models) }));
  const rows = [...menu.map((m) => ({ id: m.id, name: m.name })), ...extra];
  const send = (next: { enabled: boolean; maxCalls: number; models: string[] }) => {
    const calls = Math.min(CALLS_HARD, Math.max(1, Math.round(next.maxCalls)));
    void op({ type: "set_code_mode", enabled: next.enabled, max_calls: calls, models: next.models });
  };
  const toggleModel = (id: string) => {
    const modelsNext = selected.includes(id) ? selected.filter((m) => m !== id) : [...selected, id];
    send({ enabled, maxCalls, models: modelsNext });
  };
  return (
    <div data-testid="her-code-mode">
      <h3 className="fhead">{t("model.code")}</h3>
      <div className="fgroup">
        <div className="frow">
          <span className="fl">{t("model.codeEnabled")}</span>
          <button
            className={`sw ${enabled ? "on" : ""}`}
            type="button"
            role="switch"
            aria-checked={enabled}
            aria-label={t("model.codeEnabled")}
            data-testid="her-code-enabled"
            onClick={() => send({ enabled: !enabled, maxCalls, models: selected })}
          />
        </div>
        <div className="frow">
          <span className="fl">{t("model.codeCalls")}</span>
          <div className="fv">
            <input
              className="hp-num"
              type="number"
              min={1}
              max={CALLS_HARD}
              value={maxCalls}
              aria-label={t("model.codeCalls")}
              data-testid="her-code-max-calls"
              onChange={(e) => {
                const n = Number(e.target.value);
                if (Number.isFinite(n)) send({ enabled, maxCalls: n, models: selected });
              }}
            />
          </div>
        </div>
      </div>
      {maxCalls > CALLS_WARN && <p className="set-note warn" data-testid="her-code-calls-warn">{t("model.codeCallsWarn")}</p>}
      <p className="set-note">{t("model.codeTimeout", { timeout, max: timeoutMax })}</p>
      <h3 className="fhead">{t("model.codeModels")}</h3>
      <div className="fgroup" data-testid="her-code-models">
        {rows.map((m) => (
          <label key={m.id} className="frow" data-testid={`her-code-model-${m.id}`}>
            <input type="checkbox" checked={selected.includes(m.id)} onChange={() => toggleModel(m.id)} />
            <span className="ft">
              <span className="fn">{m.name}</span>
              <span className="fdesc">{m.id}</span>
            </span>
          </label>
        ))}
      </div>
      <p className="set-note">{t("model.codeNote")}</p>
    </div>
  );
}

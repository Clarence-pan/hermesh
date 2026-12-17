import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { SessionView } from "@hermesh/her-client";
import type { ThinkingLevel } from "@hermesh/her-protocol";
import { Icon } from "../icons";
import type { SendOp } from "./Approval";
import { useHer } from "./context";
import { modelTitle, thinkingFor } from "./format";
import { MAX_COOLDOWN_MINUTES, MAX_FALLBACKS, moveItem, nextFallbackModel, policyFrom, sharesProvider, type FallbackPolicy } from "./fallbacks";
import { ModelRows } from "./menus";

/**
 * 主模型下面的降级列表。顺序就是失败后的尝试顺序，每一项有自己的模型和思考强度。
 * 同一服务商只给一句提示，仍然可以保存。
 */
export function FallbackEditor({ view, op }: { view: SessionView; op: SendOp }) {
  const { t } = useTranslation("her");
  const her = useHer();
  const models = her.env.models;
  const policy = policyFrom(view.info.fallbacks);
  const [dragging, setDragging] = useState<number | null>(null);
  const send = (next: FallbackPolicy) => {
    void op({
      type: "set_fallbacks",
      models: next.models,
      threshold: Math.min(20, Math.max(1, Math.round(next.threshold))),
      cooldown_secs: Math.min(MAX_COOLDOWN_MINUTES, Math.max(1, Math.round(next.cooldownSecs / 60))) * 60,
    });
  };
  const minutes = Math.max(1, Math.round(policy.cooldownSecs / 60));
  const add = () => {
    const id = nextFallbackModel(view.info.model, policy.models.map((m) => m.model), models.models);
    if (!id || policy.models.length >= MAX_FALLBACKS) return;
    send({ ...policy, models: [...policy.models, { model: id, thinking: "default" }] });
  };
  return (
    <div data-testid="her-fallbacks">
      {view.info.active_model && <p className="set-note warn">{t("model.active", { model: modelTitle(view.info.active_model, models) })}</p>}
      <h3 className="fhead">{t("model.fallbacks")}</h3>
      <div className="fgroup">
        <div className="frow">
          <span className="fl">{t("model.threshold")}</span>
          <div className="fv">
            <input
              className="hp-num"
              type="number"
              min={1}
              max={20}
              value={policy.threshold}
              aria-label={t("model.threshold")}
              data-testid="her-failover-threshold"
              onChange={(e) => {
                const n = Number(e.target.value);
                if (Number.isFinite(n)) send({ ...policy, threshold: n });
              }}
            />
          </div>
        </div>
        <div className="frow">
          <span className="fl">{t("model.cooldown")}</span>
          <div className="fv">
            <input
              className="hp-num"
              type="number"
              min={1}
              max={MAX_COOLDOWN_MINUTES}
              value={minutes}
              aria-label={t("model.cooldown")}
              data-testid="her-failover-cooldown"
              onChange={(e) => {
                const n = Number(e.target.value);
                if (Number.isFinite(n)) send({ ...policy, cooldownSecs: n * 60 });
              }}
            />
          </div>
        </div>
      </div>
      <p className="set-note">{t("model.thresholdNote")}</p>
      <div className="fgroup">
        {policy.models.map((row, i) => {
          const others = [view.info.model, ...policy.models.filter((_, j) => j !== i).map((m) => m.model)];
          return (
            <div
              key={`${i}:${row.model}`}
              className={`hp-fb-card ${dragging === i ? "drag" : ""}`}
              data-testid={`her-fallback-${i}`}
              onDragOver={(e) => e.preventDefault()}
              onDrop={() => {
                if (dragging != null && dragging !== i) send({ ...policy, models: moveItem(policy.models, dragging, i) });
                setDragging(null);
              }}
            >
              <div className="frow hp-fb">
                <span
                  className="hp-grip"
                  draggable
                  aria-hidden="true"
                  onDragStart={() => setDragging(i)}
                  onDragEnd={() => setDragging(null)}
                >
                  <Icon name="menu" />
                </span>
                <span className="ft">
                  <span className="fn">{t("model.fallbackN", { n: i + 1 })}</span>
                </span>
                <button className="btn" type="button" aria-label={t("model.removeFallback")} data-testid={`her-fallback-remove-${i}`} onClick={() => send({ ...policy, models: policy.models.filter((_, j) => j !== i) })}>
                  <Icon name="trash" />
                </button>
              </div>
              <ModelRows
                below
                model={row.model}
                thinking={row.thinking}
                onModel={(ref) => {
                  const thinking = thinkingFor(models.models.find((m) => m.id === ref), row.thinking);
                  const modelsNext = policy.models.map((m, j) => (j === i ? { model: ref, thinking } : m));
                  send({ ...policy, models: modelsNext });
                  return thinking;
                }}
                onThinking={(level: ThinkingLevel) => {
                  send({ ...policy, models: policy.models.map((m, j) => (j === i ? { ...m, thinking: level } : m)) });
                }}
              />
              {sharesProvider(row.model, others) && <p className="set-note warn">{t("model.sameProvider")}</p>}
            </div>
          );
        })}
        <button className="frow bpn-go" type="button" data-testid="her-fallback-add" disabled={policy.models.length >= MAX_FALLBACKS || !nextFallbackModel(view.info.model, policy.models.map((m) => m.model), models.models)} onClick={add}>
          {policy.models.length >= MAX_FALLBACKS ? t("model.maxFallbacks") : t("model.addFallback")}
        </button>
      </div>
      <p className="set-note">{t("model.fallbacksNote")}</p>
    </div>
  );
}

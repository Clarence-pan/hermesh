import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import type { VoiceSettings } from "../../../shared/bridge";
import { SRow, Switch } from "./common";
import "../voice/voice.css";

/** 本机智能语音输入：默认关闭，Key 只存在这台设备上。 */
export function Voice() {
  const { t } = useTranslation("settings");
  const [draft, setDraft] = useState<VoiceSettings>();
  const [apiKey, setApiKey] = useState("");
  const [err, setErr] = useState("");
  const [ok, setOk] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    void window.hermesh?.getVoiceSettings().then(setDraft);
  }, []);

  const save = async (patch: Parameters<NonNullable<typeof window.hermesh>["setVoiceSettings"]>[0]) => {
    setErr("");
    setOk("");
    const next = await window.hermesh?.setVoiceSettings(patch);
    if (next) setDraft(next);
  };

  if (!draft) return <p className="set-note">{t("voice.loading")}</p>;

  const missing = !draft.customEndpoint && !draft.workspaceId ? t("voice.needWorkspace") : !draft.hasApiKey && !apiKey.trim() ? t("voice.needKey") : "";

  return (
    <div className="form" data-testid="voice-settings">
      <p className="set-foot">{t("voice.intro")}</p>
      <section>
        <h2 className="fhead">{t("voice.title")}</h2>
        <div className="fgroup">
          <SRow title={t("voice.enable")} desc={t("voice.enableDesc")}>
            <Switch on={draft.enabled} label={t("voice.enable")} set={(on) => void save({ enabled: on })} />
          </SRow>
        </div>
      </section>
      <section>
        <h2 className="fhead">{t("voice.provider")}</h2>
        <div className="fgroup">
          <SRow title={t("voice.bailian")} desc={t("voice.bailianDesc")} />
          <div className="voice-fields">
            <label>
              {t("voice.region")}
              <select className="field" value={draft.region} onChange={(e) => void save({ region: e.target.value as VoiceSettings["region"] })}>
                <option value="cn-beijing">{t("voice.beijing")}</option>
                <option value="ap-southeast-1">{t("voice.singapore")}</option>
              </select>
            </label>
            <label>
              {t("voice.workspace")}
              <input className="field" value={draft.workspaceId} onChange={(e) => setDraft({ ...draft, workspaceId: e.target.value })} onBlur={() => void save({ workspaceId: draft.workspaceId })} />
            </label>
            <label>
              {t("voice.apiKey")}
              <input className="field" type="password" value={apiKey} placeholder={draft.hasApiKey ? t("voice.keySaved") : ""} onChange={(e) => setApiKey(e.target.value)} onBlur={() => { if (apiKey.trim()) { void save({ apiKey }); setApiKey(""); } }} />
            </label>
            <label>
              {t("voice.endpoint")}
              <input className="field" value={draft.customEndpoint} placeholder={t("voice.endpointHint")} onChange={(e) => setDraft({ ...draft, customEndpoint: e.target.value })} onBlur={() => void save({ customEndpoint: draft.customEndpoint })} />
            </label>
            <label>
              {t("voice.model")}
              <input className="field" value={draft.model} onChange={(e) => setDraft({ ...draft, model: e.target.value })} onBlur={() => void save({ model: draft.model })} />
            </label>
          </div>
        </div>
      </section>
      <section>
        <h2 className="fhead">{t("voice.recognition")}</h2>
        <div className="fgroup">
          <div className="voice-fields">
            <label>
              {t("voice.languages")}
              <input className="field" value={draft.languageHints} onChange={(e) => setDraft({ ...draft, languageHints: e.target.value })} onBlur={() => void save({ languageHints: draft.languageHints })} />
            </label>
            <label>
              {t("voice.glossary")}
              <textarea value={draft.glossary} onChange={(e) => setDraft({ ...draft, glossary: e.target.value })} onBlur={() => void save({ glossary: draft.glossary })} />
            </label>
          </div>
          <SRow title={t("voice.keepDialect")} desc={t("voice.keepDialectDesc")}>
            <Switch on={draft.keepDialect} label={t("voice.keepDialect")} set={(on) => void save({ keepDialect: on })} />
          </SRow>
          <SRow title={t("voice.includeMeta")} desc={t("voice.includeMetaDesc")}>
            <Switch on={draft.includeMeta} label={t("voice.includeMeta")} set={(on) => void save({ includeMeta: on })} />
          </SRow>
          <SRow title={t("voice.includeTurns")} desc={t("voice.includeTurnsDesc")}>
            <Switch on={draft.includeTurns} label={t("voice.includeTurns")} set={(on) => void save({ includeTurns: on })} />
          </SRow>
        </div>
      </section>
      <div className="set-acts">
        <button className="btn" disabled={busy} data-testid="voice-test" onClick={() => {
          setBusy(true);
          setErr("");
          setOk("");
          const run = async () => {
            if (apiKey.trim()) {
              await save({ apiKey });
              setApiKey("");
            }
            if (missing && !draft.hasApiKey) throw new Error(missing);
            await window.hermesh?.testVoiceConnection();
            setOk(t("voice.testOk"));
          };
          void run().catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e))).finally(() => setBusy(false));
        }}>{busy ? t("voice.testing") : t("voice.test")}</button>
      </div>
      {(missing || err) && <p className="set-note" data-testid="voice-settings-error">{err || missing}</p>}
      {ok && <p className="set-note" data-testid="voice-settings-ok">{ok}</p>}
    </div>
  );
}

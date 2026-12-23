import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { VoiceContextInput, VoiceSettings } from "../../../shared/bridge";
import { Icon } from "../icons";
import { formatElapsed, startVoiceRecord, type VoiceRecorder } from "./record";
import "./voice.css";

type Phase = "idle" | "recording" | "transcribing";

/** 作曲器上的麦克风：仅在设置里打开智能语音输入后出现。点一下开始，再点结束并识别。 */
export function VoiceMic({ insert, context }: { insert: (text: string) => void; context: () => VoiceContextInput }) {
  const { t } = useTranslation("thread");
  const [settings, setSettings] = useState<VoiceSettings>();
  const [phase, setPhase] = useState<Phase>("idle");
  const [elapsed, setElapsed] = useState(0);
  const [error, setError] = useState("");
  const rec = useRef<VoiceRecorder | undefined>(undefined);
  const startedAt = useRef(0);
  const phaseRef = useRef<Phase>("idle");
  const holdTimer = useRef(0);
  const holding = useRef(false);
  const suppressClick = useRef(false);
  const stopWhenReady = useRef(false);
  phaseRef.current = phase;

  useEffect(() => {
    const load = () => { void window.hermesh?.getVoiceSettings().then(setSettings); };
    load();
    window.addEventListener("focus", load);
    window.addEventListener("hashchange", load);
    return () => {
      window.removeEventListener("focus", load);
      window.removeEventListener("hashchange", load);
    };
  }, []);

  useEffect(() => {
    if (phase !== "recording") return;
    const id = window.setInterval(() => setElapsed(Date.now() - startedAt.current), 200);
    return () => window.clearInterval(id);
  }, [phase]);

  if (!settings?.enabled) return null;

  const fail = (e: unknown) => {
    setError(e instanceof Error ? e.message : String(e));
    phaseRef.current = "idle";
    setPhase("idle");
  };

  const begin = async () => {
    setError("");
    const allowed = await window.hermesh?.ensureMicAccess();
    if (allowed === false) {
      setError(t("voice.micDenied"));
      return;
    }
    try {
      rec.current = await startVoiceRecord();
      startedAt.current = Date.now();
      setElapsed(0);
      setPhase("recording");
      phaseRef.current = "recording";
      if (stopWhenReady.current) {
        stopWhenReady.current = false;
        void finish();
      }
    } catch (e) {
      stopWhenReady.current = false;
      fail(e);
    }
  };

  const finish = async () => {
    const active = rec.current;
    rec.current = undefined;
    if (!active) return;
    setPhase("transcribing");
    try {
      const wav = await active.stop();
      const text = await window.hermesh?.transcribeVoice(wav, context());
      if (text) insert(text);
      setPhase("idle");
    } catch (e) {
      fail(e);
    }
  };

  const cancel = () => {
    rec.current?.cancel();
    rec.current = undefined;
    phaseRef.current = "idle";
    setPhase("idle");
  };

  return (
    <span className="voice-mic" data-testid="voice-mic">
      {phase === "recording" && (
        <>
          <span className="voice-time" data-testid="voice-elapsed">{formatElapsed(elapsed)}</span>
          <button type="button" className="voice-cancel" data-testid="voice-cancel" onClick={cancel}>{t("voice.cancel")}</button>
        </>
      )}
      {phase === "transcribing" && <span className="voice-spin" data-testid="voice-transcribing" aria-label={t("voice.transcribing")} />}
      {error && <span className="voice-err" data-testid="voice-error">{error}</span>}
      <button
        type="button"
        className={`voice-btn ${phase === "recording" ? "on" : ""}`}
        disabled={phase === "transcribing"}
        title={phase === "recording" ? t("voice.stop") : t("voice.start")}
        aria-label={phase === "recording" ? t("voice.stop") : t("voice.start")}
        data-testid="voice-mic-btn"
        onPointerDown={() => {
          holding.current = false;
          window.clearTimeout(holdTimer.current);
          holdTimer.current = window.setTimeout(() => {
            if (phaseRef.current !== "idle") return;
            holding.current = true;
            void begin();
          }, 280);
        }}
        onPointerUp={() => {
          window.clearTimeout(holdTimer.current);
          if (!holding.current) return;
          holding.current = false;
          suppressClick.current = true;
          if (phaseRef.current === "recording") void finish();
          else stopWhenReady.current = true;
        }}
        onClick={() => {
          if (suppressClick.current) {
            suppressClick.current = false;
            return;
          }
          if (phase === "idle") void begin();
          else if (phase === "recording") void finish();
        }}
      >
        <Icon name="mic" />
      </button>
    </span>
  );
}

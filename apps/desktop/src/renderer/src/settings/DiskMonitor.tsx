import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { sessions } from "../api";
import { SRow } from "./common";

const gb = (bytes: bigint) => Number(bytes) / 2 ** 30;
const toBytes = (n: number) => BigInt(Math.max(0, Math.round(n * 2 ** 30)));

/** 环境存储页上的磁盘监视间隔和两级阈值。 */
export function DiskMonitorSection({ machineId }: { machineId: string }) {
  const { t } = useTranslation("settings");
  const [interval, setIntervalSec] = useState(30);
  const [warningGb, setWarningGb] = useState(5);
  const [warningPct, setWarningPct] = useState(5);
  const [criticalGb, setCriticalGb] = useState(3);
  const [criticalPct, setCriticalPct] = useState(3);
  const [configPath, setConfigPath] = useState("");
  const [err, setErr] = useState("");
  const [ok, setOk] = useState("");
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let live = true;
    sessions.getDiskMonitor({ machineId }).then((s) => {
      if (!live) return;
      setIntervalSec(s.intervalSeconds || 30);
      setWarningGb(gb(s.warningBytes));
      setWarningPct(s.warningPercent);
      setCriticalGb(gb(s.criticalBytes));
      setCriticalPct(s.criticalPercent);
      setConfigPath(s.configPath);
      setLoaded(true);
    }).catch((e: unknown) => {
      if (live) setErr(e instanceof Error ? e.message : String(e));
    });
    return () => { live = false; };
  }, [machineId]);

  const save = async () => {
    setErr("");
    setOk("");
    try {
      const saved = await sessions.setDiskMonitor({
        machineId,
        settings: {
          intervalSeconds: interval,
          warningBytes: toBytes(warningGb),
          warningPercent: warningPct,
          criticalBytes: toBytes(criticalGb),
          criticalPercent: criticalPct,
        },
      });
      setIntervalSec(saved.intervalSeconds);
      setWarningGb(gb(saved.warningBytes));
      setWarningPct(saved.warningPercent);
      setCriticalGb(gb(saved.criticalBytes));
      setCriticalPct(saved.criticalPercent);
      setConfigPath(saved.configPath);
      setOk(t("diskMonitor.saved"));
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <section>
      <h2 className="fhead">{t("diskMonitor.title")}</h2>
      <p className="set-note">{t("diskMonitor.desc")}</p>
      <div className="fgroup">
        <SRow title={t("diskMonitor.interval")} desc={t("diskMonitor.intervalDesc")}>
          <input type="number" min={5} value={interval} disabled={!loaded} aria-label={t("diskMonitor.interval")} onChange={(e) => setIntervalSec(Number(e.target.value))} />
        </SRow>
        <SRow title={t("diskMonitor.warningGb")}>
          <input type="number" min={0} step={0.1} value={warningGb} disabled={!loaded} aria-label={t("diskMonitor.warningGb")} onChange={(e) => setWarningGb(Number(e.target.value))} />
        </SRow>
        <SRow title={t("diskMonitor.warningPct")}>
          <input type="number" min={0} step={0.1} value={warningPct} disabled={!loaded} aria-label={t("diskMonitor.warningPct")} onChange={(e) => setWarningPct(Number(e.target.value))} />
        </SRow>
        <SRow title={t("diskMonitor.criticalGb")}>
          <input type="number" min={0} step={0.1} value={criticalGb} disabled={!loaded} aria-label={t("diskMonitor.criticalGb")} onChange={(e) => setCriticalGb(Number(e.target.value))} />
        </SRow>
        <SRow title={t("diskMonitor.criticalPct")}>
          <input type="number" min={0} step={0.1} value={criticalPct} disabled={!loaded} aria-label={t("diskMonitor.criticalPct")} onChange={(e) => setCriticalPct(Number(e.target.value))} />
        </SRow>
      </div>
      <button className="btn" disabled={!loaded} onClick={() => void save()}>{t("diskMonitor.save")}</button>
      {configPath && <p className="set-note">{t("diskMonitor.configPath", { path: configPath })}</p>}
      {ok && <p className="set-note">{ok}</p>}
      {err && <p className="set-note warn">{err}</p>}
    </section>
  );
}

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import type { Preferences } from "../../../shared/bridge";
import { local } from "../api";
import { Icon } from "../icons";
import { useStore } from "../store";
import { NoLocalMachine } from "./Environment";
import { RemoteDesktop } from "./RemoteDesktop";
import { SRow, Switch } from "./common";

/**
 * Remote Control (#settings/remote): whether the owner's other devices and agents may use this
 * computer (SetLocalMachine), as Claude Code's Remote Control and Codex's "Control this Mac" are.
 * Off, this computer still works for itself. Then what may be controlled here: Remote Desktop
 * (only while others may connect), and Her's browser and computer control, set on Her's page.
 */
export function RemoteControl() {
  const { t } = useTranslation("settings");
  const th = useTranslation("her").t;
  const st = useStore();
  const m = st.machines.find((x) => x.local);
  const s = st.status;
  const only = s?.machineOnly === true;
  const account = Boolean(s?.initialized) && !s?.signedOut;
  const on = only || Boolean(s?.remoteControl);
  const [pending, setPending] = useState<boolean | null>(null);
  const [prefs, setPrefs] = useState<Preferences>();
  useEffect(() => {
    void window.hermesh?.getPreferences().then(setPrefs);
    return window.hermesh?.onPreferences(setPrefs);
  }, []);
  if (!m) return <NoLocalMachine />;
  const shown = account && (pending ?? on);
  const toggle = async (next: boolean) => {
    setPending(next);
    await st.run(() => local.setLocalMachine({ enabled: next, machineName: s?.localMachineName ?? "" }));
    setPending(null);
  };
  const foot = only
    ? ""
    : !account
      ? t("remote.signIn")
      : !shown
        ? t("remote.offNote")
        : t(prefs?.stayOnline ? "remote.onBackground" : "remote.onForeground");
  // Her's: her browser and computer control, opened on her page in the main window.
  const herPanel = (panel: "browser" | "computer") => {
    window.hermesh?.showInMain({ her: `${m.machineId}/${panel}` });
    setTimeout(() => window.close(), 0);
  };
  const herRow = (panel: "browser" | "computer", title: string) => (
    <button className="frow go" aria-label={title} onClick={() => herPanel(panel)}>
      <div className="ft">
        <div className="fn">{title}</div>
      </div>
      <span className="fv-side">{t("remote.inHer")}</span>
      <Icon name="ext" className="sm chev" />
    </button>
  );
  const her = !only && m.her?.enabled;
  return (
    <div className="form">
      <div>
        <h2 className="fhead set-this-head">
          <span>{m.machineName}</span>
          <small>{t("thisMac")}</small>
          {shown && <span className={`set-pill ${m.online ? "on" : ""}`}><i />{t(m.online ? "env.online" : "env.offline")}</span>}
        </h2>
        {!only && (
          <div className="fgroup">
            <SRow title={t("remote.allow")} desc={t("remote.allowDesc")}>
              <Switch on={shown} label={t("remote.allow")} disabled={!account || pending !== null} set={(v) => void toggle(v)} />
            </SRow>
          </div>
        )}
        {foot && <p className="set-foot">{foot}</p>}
      </div>
      <RemoteDesktop
        m={m}
        off={!shown && !only}
        rows={her && (
          <>
            {herRow("browser", th("caps.browserTitle"))}
            {window.hermesh?.platform === "darwin" && herRow("computer", th("caps.computerTitle"))}
          </>
        )}
      />
    </div>
  );
}

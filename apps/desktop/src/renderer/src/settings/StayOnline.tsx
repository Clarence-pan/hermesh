import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import type { LidSleep, LoginItem, Preferences } from "../../../shared/bridge";
import { useStore } from "../store";
import { SRow, Switch } from "./common";

/**
 * Run in the background (docs/settings-environments.md §5.4): Hermesh's service starts at login
 * and goes on running, with its tasks and Her, once the window is closed or the app quit; on a
 * MacBook, also whether closing the lid keeps it running. In General, as a login item is: this
 * computer's own tasks need it as much as Remote Control does. Turning it off asks first.
 */
export function StayOnline({ children }: { children?: React.ReactNode }) {
  const { t } = useTranslation("settings");
  const st = useStore();
  const [prefs, setPrefs] = useState<Preferences>();
  const [login, setLogin] = useState<LoginItem>();
  const [lid, setLid] = useState<LidSleep>();
  useEffect(() => {
    const refresh = () => {
      window.hermesh?.loginItem().then(setLogin);
      window.hermesh?.lidSleep().then(setLid);
    };
    window.hermesh?.getPreferences().then(setPrefs);
    refresh();
    const offPrefs = window.hermesh?.onPreferences((p) => {
      setPrefs(p);
      refresh();
    });
    const offFocus = window.hermesh?.onWindowFocus((focused) => focused && refresh());
    return () => {
      offPrefs?.();
      offFocus?.();
    };
  }, []);
  const on = prefs?.stayOnline ?? false;
  const lidOn = prefs?.keepAwakeLidClosed ?? false;
  const waitingApproval = (on && Boolean(login?.needsApproval)) || (lidOn && Boolean(lid?.needsApproval));
  useEffect(() => {
    if (!waitingApproval) return;
    const timer = setInterval(() => {
      window.hermesh?.loginItem().then(setLogin);
      window.hermesh?.lidSleep().then(setLid);
    }, 1_000);
    return () => clearInterval(timer);
  }, [waitingApproval]);
  const apply = async (v: boolean) => {
    const p = await window.hermesh?.setPreferences({ stayOnline: v });
    if (p) setPrefs(p);
    setLogin(await window.hermesh?.loginItem());
  };
  const set = (v: boolean) =>
    v
      ? void apply(true)
      : st.set({
          sheet: { kind: "confirm", title: t("stayOnline.offTitle"), message: t("stayOnline.offMessage"), button: t("stayOnline.offButton"), safe: true, run: () => apply(false) },
        });
  const setLidSwitch = async (v: boolean) => {
    const p = await window.hermesh?.setPreferences({ keepAwakeLidClosed: v });
    if (p) setPrefs(p);
    setLid(await window.hermesh?.lidSleep());
  };
  const approval = (
    <>
      {" "}
      <span className="warn">{t("general.loginItemsApproval")}</span>{" "}
      <button className="link" onClick={() => window.hermesh?.openLoginItems()}>{t("general.openSystemSettings")}</button>
    </>
  );
  return (
    <div className="fgroup">
      <SRow title={t("stayOnline.title")} desc={<>{t("stayOnline.desc")}{on && login?.needsApproval && approval}</>}>
        <Switch on={on} label={t("stayOnline.title")} disabled={!prefs} set={set} />
      </SRow>
      {lid?.supported && (
        <SRow title={t("stayOnline.lidTitle")} desc={<>{t("stayOnline.lidDesc")}{lidOn && lid.needsApproval && approval}</>}>
          <Switch on={lidOn} label={t("stayOnline.lidTitle")} disabled={!prefs} set={(v) => void setLidSwitch(v)} />
        </SRow>
      )}
      {children}
    </div>
  );
}

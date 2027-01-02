import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Icon } from "./icons";
import { addActions, openAdd } from "./overview/actions";
import { DiskAlerts } from "./overview/DiskAlert";
import { EnvironmentCard } from "./overview/EnvironmentCard";
import { LinkMap, machineKey } from "./overview/Map";
import { Through } from "./overview/Through";
import { enterLightweightFromOverview } from "./overview/lightweight";
import { useNow, useStore } from "./store";
import "./overview/overview.css";
import "./overview/environments.css";

const adds = addActions.filter((a) => a.id === "newGrant" || a.id === "addMachine");

// The environments (docs/environments.md), from the account menu and ⌘1: the link map of grants, machines and projects,
// and under it a card for every machine, or the tasks through the node picked on the map. On a machine only it is this
// Mac's: its own map and card, with nothing to connect, add or manage.
export function Environments() {
  const { t } = useTranslation("overview");
  const tc = useTranslation("common").t;
  const ts = useTranslation("sheets").t;
  const st = useStore();
  const now = useNow(30_000);
  const only = st.status?.machineOnly === true;
  const [pick, setPick] = useState("");
  // What the pointer is on, a node or a machine's card: each lights the other.
  const [hover, setHover] = useState<string | null>(null);
  // A reminder's machine: its card is brought into view, ringed for a moment.
  const [ring, setRing] = useState("");
  const asked = st.selection;
  useEffect(() => {
    if (asked.kind !== "environments" || !asked.machine) return;
    setPick("");
    setRing(asked.machine);
    const done = setTimeout(() => setRing(""), 2200);
    return () => clearTimeout(done);
  }, [asked]);
  const online = st.machines.filter((m) => m.online).length;
  const down = st.status?.initialized && !st.status.relayConnected;
  return (
    <>
      <div className="env-aura" aria-hidden="true" />
      <div className="ctool drag">
        <div className="ctitle" />
      </div>
      <div className="cscroll env-s">
        <div className="ov">
          <div className="ov-h">
            <div className="ov-t">
              <h1>{t("title")}</h1>
              {(online > 0 || down) && <span>{down ? tc("tray.down") : tc("tray.online", { count: online })}</span>}
            </div>
            <div className="env-acts">
              {!only && adds.map((a) => <button key={a.id} className="btn" onClick={() => openAdd(st, a.id)}>{a.label}</button>)}
              {/* 用量和额度已在头像菜单；环境页标题右侧保留轻量模式入口。 */}
              <button
                type="button"
                className="ov-lw"
                data-testid="overview-lightweight"
                aria-label={t("lightweight")}
                title={t("lightweight")}
                onClick={() => void enterLightweightFromOverview(window.hermesh?.setPreferences.bind(window.hermesh))}
              >
                <Icon name="feather" />
              </button>
            </div>
          </div>
          <DiskAlerts />
          <section aria-label={t("map.title")}>
            <div className="sec-h">
              {t("map.title")}
              {/* A machine only has no grants to manage. */}
              {!only && <button className="link" onClick={() => window.hermesh?.openSettings("grants")}>{t("working.manageAccess")}</button>}
            </div>
            <LinkMap pick={pick} onPick={setPick} hover={hover} onHover={setHover} now={now} />
          </section>
          {pick ? (
            <Through pick={pick} onClear={() => setPick("")} />
          ) : (
            <section aria-label={t("envs.all")}>
              <div className="sec-h">{t("envs.all")}</div>
              <div className="devs">
                {[...st.machines]
                  .sort((a, b) => Number(b.local) - Number(a.local) || Number(b.online) - Number(a.online))
                  .map((m) => {
                    const key = machineKey(m.machineId);
                    return <EnvironmentCard key={key} m={m} now={now} lit={hover === key} ring={ring === m.machineId} onHover={(over) => setHover(over ? key : null)} />;
                  })}
                {st.machines.length < 2 && !only && (
                  <button className="dev add" onClick={() => openAdd(st, "addMachine")}>
                    <b><Icon name="plus" className="sm" />{t("add.addMachine")}</b>
                    {ts("addMachine.sub")}
                  </button>
                )}
              </div>
            </section>
          )}
        </div>
      </div>
    </>
  );
}

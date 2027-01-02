import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import type { Machine } from "@hermesh/proto/local";
import { MachineProblemKind } from "@hermesh/proto/machine";
import { agoText, dateOf, formatBytes, isActive, machineConnectionState, platformTitle } from "@hermesh/core";
import { AgentLogo } from "@hermesh/ui";
import { pressable } from "../components";
import { problemBody, problemShort, problemsOf, severe } from "../health";
import { Cat } from "../her/Cat";
import { EnvironmentBadge, Icon } from "../icons";
import { isTrustedDevice, machineMenu } from "../machineMenu";
import { openRemoteDesktop } from "../screen/ScreenPanel";
import { remoteDesktopOf } from "../screenModel";
import { runningOn, useMachineUpdate } from "../settings/Environment";
import { useStore } from "../store";

/** The coding agents a machine can run now, faint while not signed in. */
export function MachineAgents({ m, size }: { m: Machine; size: number }) {
  const { t } = useTranslation("overview");
  return (m.status?.agents ?? [])
    .filter((a) => a.available && !a.disabled)
    .map((a) => (
      <span key={a.name} className={a.loggedIn ? "" : "out"} title={a.loggedIn ? undefined : t("map.notSignedIn")}>
        <AgentLogo agent={a.name} size={size} />
      </span>
    ));
}

/**
 * A machine on the environments page: what it is and how it stands; under a line, what it runs (its coding agents,
 * and Her where she runs), how this computer reaches it, and what is left on its disk. It opens the machine's settings.
 */
export function EnvironmentCard({ m, now, lit, ring, onHover }: { m: Machine; now: Date; lit: boolean; ring: boolean; onHover: (over: boolean) => void }) {
  const { t } = useTranslation("overview");
  const tc = useTranslation("common").t;
  const ts = useTranslation("settings").t;
  const st = useStore();
  const update = useMachineUpdate(m);
  const card = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (ring) card.current?.scrollIntoView({ block: "nearest", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
  }, [ring]);
  const live = m.online || m.local;
  const platform = m.status?.platform ?? "";
  const trusted = m.local ? isTrustedDevice(st) : st.devices.some((d) => d.machineId === m.machineId && !d.thisDevice);
  const problems = live ? problemsOf(m) : [];
  const free = m.status?.diskFreeBytes ?? 0n;
  const menuLabel = tc("sidebar.machineMenu", { machine: m.machineName });
  return (
    <div
      ref={card}
      className={`card dev ${live ? "" : "off"} ${lit ? "lit" : ""} ${ring ? "ring" : ""}`}
      data-testid={`environment-${m.machineName}`}
      aria-label={m.machineName}
      {...pressable(() => window.hermesh?.openSettings(`env/${m.machineId}`))}
      onContextMenu={(e) => (e.preventDefault(), void machineMenu(st, m))}
      onMouseEnter={() => onHover(true)}
      onMouseLeave={() => onHover(false)}
    >
      <div className="dev-h">
        <EnvironmentBadge machine={m} size="xl" tiled />
        <div className="dev-t">
          <b>
            <span>{m.machineName}</span>
            {trusted && <span className="dev-ok" title={ts("machines.trustedDevice")}><Icon name="shield" /></span>}
          </b>
          <small>
            <span>{[m.local ? t("thisMac") : "", platformTitle(platform), update.offered || update.phase ? `Hermesh ${m.status?.version || m.version}` : ""].filter(Boolean).join(" · ")}</span>
            {update.offered && <button className="link" onClick={(e) => (e.stopPropagation(), update.prompt())}>{ts("machines.updateButton")}</button>}
            {update.phase && <i>{ts(update.phase === "waiting" ? "machines.updateWaiting" : "machines.updating")}</i>}
          </small>
          <span className="dev-st">
            {problems[0] && (
              <>
                <span className={severe(problems[0]) ? "bad" : "warn"} title={problemBody(m, problems[0])}>
                  <Icon name="warn" />
                  {problemShort(problems[0])}
                </span>
                ·
              </>
            )}
            <State m={m} now={now} updating={!!update.phase} />
          </span>
        </div>
        <div className="dev-a">
          {live && remoteDesktopOf(m, isTrustedDevice(st)) === "ready" && (
            <button className="tb" title={tc("sessionMenu.remoteDesktop")} aria-label={tc("sessionMenu.remoteDesktop")} onClick={(e) => (e.stopPropagation(), openRemoteDesktop(st, m.machineId))}>
              <Icon name="remote" />
            </button>
          )}
          <button
            className="tb"
            title={menuLabel}
            aria-label={menuLabel}
            aria-haspopup="menu"
            onClick={(e) => {
              e.stopPropagation();
              const r = e.currentTarget.getBoundingClientRect();
              void machineMenu(st, m, { x: r.left, y: r.bottom + 4 });
            }}
          >
            <Icon name="more" />
          </button>
        </div>
      </div>
      <div className="dev-f">
        {live ? (
          <>
            <span className="dev-ags">
              <MachineAgents m={m} size={17} />
              {m.her?.enabled && <span className="gcat" title={t("envs.herRuns")}><Cat small /></span>}
            </span>
            <span><Reach m={m} /></span>
            {free > 0n && (
              <span className={problems.some((p) => p.kind === MachineProblemKind.DISK) ? "warn" : ""}>{t("envs.diskLeft", { free: formatBytes(free, platform) })}</span>
            )}
          </>
        ) : (
          <span>{t("envs.offlineNote")}</span>
        )}
      </div>
    </div>
  );
}

/** Whether it answers, and how much runs there: what its badge's dot says, in words. */
function State({ m, now, updating }: { m: Machine; now: Date; updating: boolean }) {
  const { t } = useTranslation("overview");
  const ts = useTranslation("settings").t;
  const st = useStore();
  const n = runningOn(st, m.machineId);
  const seen = dateOf(m.lastSeen);
  switch (machineConnectionState(m)) {
    case "offline":
      return updating ? ts("machines.updating") : ts("env.offlineSince", { ago: seen ? agoText(seen, now) : "—" });
    case "unreachable":
      return t("envs.notResponding");
    case "connecting":
      return t("envs.connecting");
    case "paused":
      return ts("env.paused");
    case "online":
    case "slow":
      break;
  }
  if (n === 0) return ts("env.online");
  return (
    <>
      {st.sessions.some((s) => s.machineId === m.machineId && isActive(s)) && <span className="run-dots" aria-hidden="true"><i /><i /><i /></span>}
      {ts("env.running", { count: n })}
    </>
  );
}

/** How this computer reaches it: in place, or over which path and how fast; nothing until a tunnel is up. */
function Reach({ m }: { m: Machine }) {
  const { t } = useTranslation("overview");
  const tc = useTranslation("common").t;
  if (m.local) return tc("sidebar.here");
  const words = {
    direct_lan: t("envs.lan"),
    quic_lan: t("envs.lan"),
    direct_ipv6: t("envs.ipv6"),
    quic_ipv6: t("envs.ipv6"),
    relay: t("envs.relay"),
  }[m.tunnel?.path ?? ""];
  if (!words) return null;
  return m.tunnel?.rttMs ? `${words} · ${m.tunnel.rttMs} ms` : words;
}

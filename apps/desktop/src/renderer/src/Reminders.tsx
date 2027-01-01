import { useEffect, useState, type ReactElement } from "react";
import { useTranslation } from "react-i18next";
import type { PairingDetails } from "@hermesh/proto/local";
import { MachineProblemKind } from "@hermesh/proto/machine";
import { asksOf, dateOf, displayTitle } from "@hermesh/core";
import { i18n } from "../../shared/i18n";
import { openPublishPanel, openSharePanel } from "./commands";
import { useLeave } from "./components";
import { diskFree, problemBody, problemsOf, problemTitle, severe } from "./health";
import { Icon } from "./icons";
import { useImportReminder } from "./importReminder";
import { ReminderCard } from "./ReminderCard";
import { isPutOff, problemKey, withoutSolved } from "./putOff";
import { putOffRequest, RequestDetail, requestIcon, requestsInOrder } from "./RequestCards";
import { personName } from "./share/model";
import { viewerPerson } from "./share/published";
import { pairingTitle } from "./sheets/Pairing";
import { useNow, useStore } from "./store";
import { useUpdateToTell } from "./update";
import { windowKind } from "./windowKind";

/**
 * The sidebar's reminders, over the account: what waits for the owner that no session's row shows. One card is in
 * front, the others behind it; with more than one, the line over them lists them all.
 */
export function Reminders() {
  const { t } = useTranslation("common");
  const cards = useReminders();
  const many = cards.length > 1;
  const [opened, setOpened] = useState(false);
  useEffect(() => {
    if (!many) setOpened(false);
  }, [many]);
  if (cards.length === 0) return null;
  const all = opened && many;
  return (
    <section className={`rem ${all ? "open" : `n${Math.min(3, cards.length)}`}`} aria-label={t("reminders.title")}>
      {many && (
        <button className="rem-h" aria-expanded={all} onClick={() => setOpened(!all)}>
          <span>{t("reminders.title")}</span>
          <em>{cards.length}</em>
          <Icon name="chevD" className="sm" />
        </button>
      )}
      <div className="rem-deck">
        {!all && cards.length > 2 && <i className="rem-b b2" />}
        {!all && many && <i className="rem-b b1" />}
        {all ? cards : cards[0]}
      </div>
    </section>
  );
}

/** What a reminder says once it is closed: where it is found from then on, or that it is back in a day. */
type Later = { text: string; see?: () => void; daily?: boolean };
type Reminder = { icon: string; tint?: "y" | "r"; title: string; detail: string; tip?: string; go?: string; open: () => void };

/** Every reminder's card, what presses most first. */
function useReminders(): ReactElement[] {
  const { t } = useTranslation("common");
  const to = useTranslation("overview").t;
  const tsh = useTranslation("share").t;
  const tu = useTranslation("updates").t;
  const st = useStore();
  const now = useNow(60_000).getTime();
  const owner = !st.status?.machineOnly;
  const { putOff, set } = st;
  useEffect(() => {
    const left = withoutSolved(putOff, st.machines, now);
    if (left !== putOff) set({ putOff: left });
  }, [putOff, st.machines, now, set]);
  // The signer the app carries, newer than the one set up (Windows): it signs what the old one can't show.
  const [signer, setSigner] = useState<string>();
  useEffect(() => {
    if (owner) window.hermesh?.signerUpdate().then(setSigner, () => {});
  }, [owner]);
  const update = useUpdateToTell();
  const importing = useImportReminder();

  const cards: ReactElement[] = [];
  const card = (key: string, { icon, tint, ...r }: Reminder, onClose: () => void) =>
    cards.push(<ReminderCard key={key} id={`reminder-${key.split(":")[0]}`} face={<span className={`req-i ${tint ?? ""}`}><Icon name={icon} /></span>} {...r} onClose={onClose} />);
  const remind = (key: string, r: Reminder, { text, see, daily }: Later) => {
    if (isPutOff(putOff, key, now, daily)) return;
    card(key, r, () => {
      set({ putOff: { ...putOff, [key]: Date.now() } });
      st.show(text, undefined, false, see && { label: i18n.t("sheets:importSessions.goSee"), run: see });
    });
  };
  const titleOf = (sessionId: string) => {
    const s = st.sessions.find((x) => x.sessionId === sessionId);
    return s ? displayTitle(s) : "";
  };

  // Requests to connect are the main window's, as their cards over its page are.
  if (owner && windowKind === "main") cards.push(...requestsInOrder(st).map((p) => <Request key={p.code} p={p} />));
  // A machine kept from working, while it is known to be.
  for (const m of st.machines.filter((x) => x.local || x.online)) {
    for (const p of problemsOf(m)) {
      const key = problemKey(m, p);
      const see = () => set({ selection: { kind: "environments", machine: m.machineId } });
      // Opened, it is told: the machine's card there goes on saying it.
      const open = () => (set({ putOff: { ...putOff, [key]: Date.now() } }), see());
      remind(
        key,
        { icon: "warn", tint: severe(p) ? "r" : "y", title: problemTitle(m, p), detail: p.kind === MachineProblemKind.DISK ? t("reminders.diskLeft", { free: diskFree(m, p) }) : problemBody(m, p), tip: problemBody(m, p), open },
        { text: t("reminders.problemLater"), see },
      );
    }
  }
  if (owner) {
    // Requests to see a session, on the device that made the link: only it can confirm them (docs/collaboration.md §3.1).
    for (const r of st.sharing?.requests ?? []) {
      if (!r.here) continue;
      remind(
        `share:${r.offerId}`,
        { icon: "persons", title: tsh("attention.asks", { name: personName(r.requester) }), detail: titleOf(r.sessionId), open: () => openSharePanel(st, r.sessionId) },
        { text: t("reminders.shareLater") },
      );
    }
  }
  // People who ask to see a session shared on the web (docs/session-web-share.md §5.4).
  for (const p of st.published?.sessions ?? []) {
    for (const v of asksOf(p)) {
      remind(
        `page:${p.sessionId}:${v.viewerId}`,
        { icon: "globe", title: tsh("web.notice", { name: personName(viewerPerson(v)) }), detail: titleOf(p.sessionId), open: () => openPublishPanel(st, p.sessionId) },
        { text: t("reminders.pageLater") },
      );
    }
  }
  if (owner) {
    // Invites by email to this account's own address (docs/collaboration.md §4.10).
    for (const v of st.sharing?.invitesForMe ?? []) {
      remind(
        `invite:${v.offerId}`,
        { icon: "mail", title: tsh("attention.invited", { name: personName(v.sharer) }), detail: tsh("attention.invitedDetail"), open: () => set({ sheet: { kind: "shareAccept", url: v.link } }) },
        { text: t("reminders.inviteLater") },
      );
    }
    // Access that runs out within a week.
    for (const c of st.clients) {
      const until = c.revoked ? undefined : dateOf(c.expiresAt)?.getTime();
      if (until === undefined || until - now >= 7 * 86_400_000) continue;
      const days = Math.ceil((until - now) / 86_400_000);
      remind(
        `grant:${c.clientId}:${until}`,
        {
          icon: "clock",
          tint: "y",
          title: t("reminders.grant", { label: c.label }),
          detail: days <= 0 ? to("map.expiresToday") : to("map.expiresIn", { count: days }),
          tip: t("reminders.grantDetail"),
          go: t("reminders.renew"),
          open: () => set({ sheet: { kind: "scope", clientId: c.clientId, renew: true } }),
        },
        { text: t("reminders.grantLater"), see: () => window.hermesh?.openSettings("grants") },
      );
    }
    if (signer) {
      const open = () =>
        void st.run(async () => {
          await window.hermesh?.updateSigner();
          setSigner(await window.hermesh?.signerUpdate());
        }, t("reminders.signerUpdated"));
      remind(
        `signer:${signer}`,
        { icon: "shield", title: t("reminders.signer"), detail: t("reminders.signerHas", { version: signer }), tip: t("reminders.signerDetail", { version: signer }), go: t("reminders.updateSigner"), open },
        { text: t("reminders.dayLater"), daily: true },
      );
    }
  }
  if (update) {
    // Opening it never restarts; the main process keeps when it was closed, for every window.
    card("update", { icon: "arrowD", title: tu(update.ready ? "ready" : "available"), detail: tu("version", { version: update.version }), open: () => window.hermesh?.openUpdates() }, () => {
      void window.hermesh?.snoozeUpdate();
      st.show(t("reminders.dayLater"));
    });
  }
  if (importing) cards.push(importing);
  return cards;
}

/** A request to connect: to look at, or not now. */
function Request({ p }: { p: PairingDetails }) {
  const { t } = useTranslation("sheets");
  const st = useStore();
  const { leaving, leave } = useLeave(() => putOffRequest(st, p));
  return (
    <div className={`imr two ${leaving ? "leaving" : ""}`} data-testid="reminder-request">
      <span className="req-i"><Icon name={requestIcon(p)} /></span>
      <span className="imr-txt">
        <b>{pairingTitle(p)}</b>
        <small><RequestDetail p={p} /></small>
      </span>
      <span className="imr-acts">
        <button className="btn" onClick={leave}>{t("deny")}</button>
        <button className="btn primary" onClick={() => st.set({ sheet: { kind: "pairing", code: p.code } })}>{t("requests.view")}</button>
      </span>
    </div>
  );
}

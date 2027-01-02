import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { PairingKind } from "@hermesh/proto/identity";
import type { PairingDetails } from "@hermesh/proto/local";
import { i18n } from "../../shared/i18n";
import { Icon } from "./icons";
import { layoutOf } from "./layout";
import { pairingTitle } from "./sheets/Pairing";
import type { Store } from "./store";
import { useStore } from "./store";

/** The requests waiting for the owner, the one asked for (`frontRequest`) first. */
export const requestsInOrder = (st: Store) => [...st.pairings].sort((a, b) => Number(b.code === st.frontRequest) - Number(a.code === st.frontRequest));

export const requestIcon = (p: PairingDetails) => (p.kind === PairingKind.DEVICE ? "shield" : p.kind === PairingKind.CLIENT ? "key" : "server");

/** The code to compare, unless the owner said the request is theirs, then who asks: a narrow sidebar cuts the end off. */
export function RequestDetail({ p }: { p: PairingDetails }) {
  const { t } = useTranslation("sheets");
  const who = p.platform || p.hostname;
  if (p.confirmed) return <>{t("pairing.confirmed", { who })}</>;
  return (
    <>
      {t("requests.code")} <span className="mono">{p.verificationCode}</span>
      {who && ` · ${who}`}
    </>
  );
}

/** A request's Deny, as its sheet's: put off, not refused. */
export function putOffRequest(st: Store, p: PairingDetails) {
  st.set({ dismissed: [...st.dismissed, p.code] });
  st.show(i18n.t("sheets:pairing.putOff"));
}

/**
 * The requests waiting for the owner while the sidebar, whose reminders list
 * them, is hidden: a card at the bottom right of the main window, the others
 * stacked under it. They stay until answered or put off and take nothing else
 * from the window. View opens the request's sheet, where it is approved (with
 * Touch ID or Windows Hello).
 */
export function RequestCards() {
  const { t } = useTranslation("sheets");
  const st = useStore();
  const bottom = useAboveBottomBar();
  if (st.sheet || layoutOf(st).sidebar !== "hidden" || st.status?.machineOnly || st.pairings.length === 0) return null;
  const list = requestsInOrder(st);
  const p = list[0];
  return (
    <section className="reqs" style={{ bottom }} aria-label={t("requests.label")}>
      {list.length > 2 && <div className="req-back b2" />}
      {list.length > 1 && <div className="req-back b1" />}
      <div className="req" key={p.code}>
        <div className="req-h">
          <span className="req-i">
            <Icon name={requestIcon(p)} />
          </span>
          <div className="req-t">
            <b>{pairingTitle(p)}</b>
            <span><RequestDetail p={p} /></span>
          </div>
          {list.length > 1 && <span className="req-n">{t("requests.count", { n: 1, total: list.length })}</span>}
        </div>
        <div className="req-acts">
          <button className="btn" onClick={() => putOffRequest(st, p)}>{t("deny")}</button>
          <button className="btn primary" onClick={() => st.set({ sheet: { kind: "pairing", code: p.code } })}>{t("requests.view")}</button>
        </div>
      </div>
    </section>
  );
}

/** A request from a notification or the menu bar: its card in front, no longer put off. */
export function frontRequest(st: Store, code: string) {
  // "Connect Your Agent" shows its agent's request itself.
  if (st.sheet?.kind === "newGrant" && st.pairings.some((p: PairingDetails) => p.code === code && p.kind === PairingKind.CLIENT)) return;
  st.set({ frontRequest: code, dismissed: st.dismissed.filter((c) => c !== code) });
}

/** How far up the cards sit: over a session's bar at the bottom, or the Her entry's composer, when one shows. */
export function useAboveBottomBar(): number {
  const [bottom, setBottom] = useState(20);
  useEffect(() => {
    const content = document.querySelector(".content");
    if (!content) return;
    let bar: Element | null = null;
    const sizes = new ResizeObserver(() => measure());
    const measure = () => {
      // Of several panes, the one in the corner the cards are in.
      const now = (content.querySelector(".split.many .pane.last") ?? content).querySelector(".cbar, .her-main .cmp-col");
      if (now !== bar) {
        if (bar) sizes.unobserve(bar);
        if (now) sizes.observe(now);
        bar = now;
      }
      setBottom(bar ? Math.round(content.getBoundingClientRect().bottom - bar.getBoundingClientRect().top) + 12 : 20);
    };
    const changes = new MutationObserver(measure);
    changes.observe(content, { childList: true, subtree: true });
    measure();
    return () => {
      changes.disconnect();
      sizes.disconnect();
    };
  }, []);
  return bottom;
}

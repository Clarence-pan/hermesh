import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { pressable, useLeave } from "./components";
import { Icon } from "./icons";
import "./reminders.css";

/**
 * A reminder of the sidebar's (Reminders.tsx): what it is about; pressed, it opens where that is dealt with. `go` is
 * the action in a word, a chevron without one; `tip` says more than `detail` while the pointer rests on the card.
 */
export function ReminderCard({ id, face, title, detail, tip, go, open, close, onClose }: {
  id: string; face: ReactNode; title: string; detail: string; tip?: string; go?: string; open: () => void; close?: string; onClose: () => void;
}) {
  const { t } = useTranslation("sheets");
  const { leaving, leave } = useLeave(onClose);
  return (
    <div className={`imr ${leaving ? "leaving" : ""}`} title={`${title}\n${tip ?? detail}`} data-testid={id} {...pressable(open)}>
      {face}
      <span className="imr-txt">
        <b>{title}</b>
        <small>{detail}</small>
      </span>
      {go ? <span className="imr-go">{go}</span> : <Icon name="chevR" className="imr-chev" />}
      <button type="button" className="imr-x" aria-label={close ?? t("close")} title={close ?? t("close")} data-testid={`${id}-dismiss`} onClick={(e) => (e.stopPropagation(), leave())}>
        <Icon name="x" className="sm" />
      </button>
    </div>
  );
}

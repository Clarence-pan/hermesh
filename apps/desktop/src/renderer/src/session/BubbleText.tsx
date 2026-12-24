import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { displayProjectMentions } from "@hermesh/core";
import { Icon } from "../icons";
import { BUBBLE_MAX_LINES, exceedsLineLimit, hasExplicitLineOverflow } from "./bubbleFold";
import { useProjectRefs } from "./useProjectRefs";
import { useRowState } from "./useRowState";

const FALLBACK_LINE_RATIO = 1.625;

/**
 * User message text inside `.bub`: automatically collapses messages taller than 6 visual lines with a
 * bottom fade mask and an inline Expand/Collapse toggle, while leaving the full text in the DOM for
 * selection, quoting, and copying.
 */
export function BubbleText({ text, stateId }: { text: string; stateId?: string }) {
  const { t } = useTranslation("common");
  const projects = useProjectRefs();
  // 重名项目在气泡里带上环境，避免看起来像发出了所有同名项目。
  const shown = displayProjectMentions(text, projects);
  const ref = useRef<HTMLSpanElement>(null);
  const [expanded, setExpanded] = useRowState<boolean>(stateId ? `bub-open:${stateId}` : undefined, false);
  const [overflows, setOverflows] = useState<boolean>(() => hasExplicitLineOverflow(shown, BUBBLE_MAX_LINES));

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => {
      const style = getComputedStyle(el);
      const lh = parseFloat(style.lineHeight) || parseFloat(style.fontSize) * FALLBACK_LINE_RATIO;
      setOverflows(exceedsLineLimit(el.scrollHeight, lh, BUBBLE_MAX_LINES));
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [shown]);

  const toggle = () => {
    const collapsing = expanded;
    setExpanded(!expanded);
    if (!collapsing) return;
    const bubble = ref.current?.closest<HTMLElement>(".um");
    const scroller = bubble?.closest<HTMLElement>(".tr, .dwrap");
    if (!bubble || !scroller) return;
    if (bubble.getBoundingClientRect().top < scroller.getBoundingClientRect().top) {
      requestAnimationFrame(() => bubble.scrollIntoView({ block: "nearest" }));
    }
  };

  const clamped = overflows && !expanded;

  return (
    <>
      <span ref={ref} className={clamped ? "bub-t clamped" : "bub-t"}>
        {shown}
      </span>
      {overflows && (
        <button
          type="button"
          className="bub-fold"
          aria-expanded={expanded}
          data-testid="bubble-fold-toggle"
          onClick={toggle}
        >
          <span>{t(expanded ? "message.collapse" : "message.expand")}</span>
          <Icon name="chevD" className="sm" />
        </button>
      )}
    </>
  );
}

import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";

/** 建议列表锚在输入框上：框内用最近的 .cmp，否则找同一列里的输入框。 */
function composerOf(from: HTMLElement | null): HTMLElement | null {
  if (!from) return null;
  const inside = from.closest(".cmp");
  if (inside instanceof HTMLElement) return inside;
  const found = from.closest(".cmp-col")?.querySelector(".cmp");
  return found instanceof HTMLElement ? found : null;
}

/** `/` `@` `$` 提示：挂到 body 上，浮在输入框上方，不撑开输入框。 */
export function SuggestPopover({ testId, listRef, onClose, children }: {
  testId: string;
  listRef: RefObject<HTMLDivElement | null>;
  onClose?: () => void;
  children: ReactNode;
}) {
  const mark = useRef<HTMLSpanElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const [style, setStyle] = useState<CSSProperties>({ position: "fixed", visibility: "hidden" });

  useLayoutEffect(() => {
    const place = () => {
      const composer = composerOf(mark.current);
      if (!composer) return;
      const r = composer.getBoundingClientRect();
      const gap = 6;
      const pad = 8;
      const width = Math.min(r.width, innerWidth - pad * 2);
      const left = Math.min(Math.max(pad, r.left), Math.max(pad, innerWidth - pad - width));
      // 输入框在窗口底部，列表向上展开；上方空间不够时压低高度，仍然可滚动。
      const maxHeight = Math.min(240, Math.max(96, r.top - pad - gap));
      setStyle({
        position: "fixed",
        left,
        width,
        bottom: innerHeight - r.top + gap,
        maxHeight,
        visibility: "visible",
        zIndex: 40,
      });
    };
    place();
    const composer = composerOf(mark.current);
    const ro = composer ? new ResizeObserver(place) : null;
    if (composer && ro) ro.observe(composer);
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, true);
    return () => {
      ro?.disconnect();
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place, true);
    };
  }, []);

  useLayoutEffect(() => {
    if (!onClose) return;
    const outside = (e: MouseEvent) => {
      const t = e.target as Node;
      if (pop.current?.contains(t)) return;
      // 点输入框本身不关，方便继续改查询。
      if (composerOf(mark.current)?.contains(t)) return;
      onClose();
    };
    document.addEventListener("mousedown", outside);
    return () => document.removeEventListener("mousedown", outside);
  }, [onClose]);

  return (
    <>
      <span ref={mark} className="th-suggest-anchor" aria-hidden="true" />
      {createPortal(
        <div
          className="th-skill-suggest"
          role="listbox"
          data-testid={testId}
          ref={(el) => {
            pop.current = el;
            listRef.current = el;
          }}
          style={style}
          // 点选时不抢走输入框焦点，方向键和回车仍由输入框处理。
          onMouseDown={(e) => e.preventDefault()}
        >
          {children}
        </div>,
        document.body,
      )}
    </>
  );
}

import { useEffect, useRef } from "react";
import { snippetPreview, type Snippet } from "@hermesh/core";
import { SuggestPopover } from "./SuggestPopover";

/** `$` 唤起的常用语提示：外观与 `/` 技能列表一致，同样浮在输入框上方。 */
export function SnippetSuggest({ items, active, onActive, onPick, onClose }: {
  items: Snippet[];
  active: number;
  onActive: (i: number) => void;
  onPick: (item: Snippet) => void;
  onClose?: () => void;
}) {
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" });
  }, [active]);
  if (items.length === 0) return null;
  return (
    <SuggestPopover testId="snippet-suggest" listRef={list} onClose={onClose}>
      {items.slice(0, 12).map((item, i) => (
        <button
          key={item.slug}
          type="button"
          role="option"
          aria-selected={i === active}
          className={`th-skill-row ${i === active ? "on" : ""}`}
          data-testid={`snippet-suggest-${item.slug}`}
          onMouseEnter={() => onActive(i)}
          onClick={() => onPick(item)}
        >
          <span className="th-skill-name">${item.slug}</span>
          <span className="th-skill-desc">{snippetPreview(item.content)}</span>
        </button>
      ))}
    </SuggestPopover>
  );
}

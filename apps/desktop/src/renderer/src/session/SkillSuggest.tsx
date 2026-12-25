import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import type { SlashHint } from "@hermesh/core";
import { skillSuggestKeys } from "./skillSuggestKeys";
import { SuggestPopover } from "./SuggestPopover";

export { skillSuggestKeys };

/** `/` 唤起的可搜索提示：上下键移动，回车选中，Esc 关闭。浮在输入框上方。 */
export function SkillSuggest({ items, active, onActive, onPick, onClose }: {
  items: SlashHint[];
  active: number;
  onActive: (i: number) => void;
  onPick: (item: SlashHint) => void;
  onClose?: () => void;
}) {
  const { t } = useTranslation("thread");
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" });
  }, [active]);
  if (items.length === 0) return null;
  return (
    <SuggestPopover testId="skill-suggest" listRef={list} onClose={onClose}>
      {items.slice(0, 12).map((item, i) => (
        <button
          key={`${item.kind}:${item.mention}:${item.label}`}
          type="button"
          role="option"
          aria-selected={i === active}
          className={`th-skill-row ${i === active ? "on" : ""}`}
          data-testid={`skill-suggest-${item.kind}`}
          onMouseEnter={() => onActive(i)}
          onClick={() => onPick(item)}
        >
          <span className="th-skill-name">{item.kind === "skill" ? item.mention : item.label}</span>
          <span className="th-skill-desc">{item.desc}</span>
          {item.kind === "skill" && item.source && (
            <span className="th-skill-src">{t(`composer.skillSource.${item.source}`, { defaultValue: item.source })}</span>
          )}
        </button>
      ))}
    </SuggestPopover>
  );
}

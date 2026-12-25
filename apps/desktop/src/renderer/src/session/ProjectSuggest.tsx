import { useEffect, useRef } from "react";
import { projectMention, projectMentionLabel, type ProjectRef } from "@hermesh/core";
import { SuggestPopover } from "./SuggestPopover";

/** `@` 唤起的项目提示：每行带环境名，同名项目不会合成一行。浮在输入框上方。 */
export function ProjectSuggest({ items, all, active, onActive, onPick, onClose }: {
  items: ProjectRef[];
  all: ProjectRef[];
  active: number;
  onActive: (i: number) => void;
  onPick: (item: ProjectRef) => void;
  onClose?: () => void;
}) {
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" });
  }, [active]);
  if (items.length === 0) return null;
  return (
    <SuggestPopover testId="project-suggest" listRef={list} onClose={onClose}>
      {items.slice(0, 12).map((item, i) => (
        <button
          key={`${item.machineId}/${item.projectId}`}
          type="button"
          role="option"
          aria-selected={i === active}
          className={`th-skill-row ${i === active ? "on" : ""}`}
          data-testid={`project-suggest-${item.machineId}-${item.projectId}`}
          onMouseEnter={() => onActive(i)}
          onClick={() => onPick(item)}
        >
          <span className="th-skill-name">{projectMention(item, all)}</span>
          <span className="th-skill-desc">{item.description || projectMentionLabel(item, all)}</span>
          <span className="th-skill-src">{item.machineName || item.machineId}</span>
        </button>
      ))}
    </SuggestPopover>
  );
}

import { useEffect, useRef } from "react";
import { projectMention, projectMentionLabel, type ProjectRef } from "@hermesh/core";

/** `@` 唤起的项目提示：每行带环境名，同名项目不会合成一行。 */
export function ProjectSuggest({ items, all, active, onActive, onPick }: {
  items: ProjectRef[];
  all: ProjectRef[];
  active: number;
  onActive: (i: number) => void;
  onPick: (item: ProjectRef) => void;
}) {
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" });
  }, [active]);
  if (items.length === 0) return null;
  return (
    <div className="th-slash th-skill-suggest" role="listbox" data-testid="project-suggest" ref={list}>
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
    </div>
  );
}

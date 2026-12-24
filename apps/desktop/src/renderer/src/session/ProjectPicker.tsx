import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { filterProjectMentions, projectMention, projectMentionLabel, type ProjectRef } from "@hermesh/core";

/** 从 ＋ 菜单打开的可搜索项目列表，每行标明所在环境。 */
export function ProjectPicker({ projects, onPick, onClose }: {
  projects: ProjectRef[];
  onPick: (project: ProjectRef) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation("thread");
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const shown = useMemo(() => filterProjectMentions(projects, q), [projects, q]);
  return (
    <div className="th-skill-picker" data-testid="project-picker" role="dialog" aria-label={t("composer.citeProject")}>
      <input
        className="th-skill-search"
        value={q}
        autoFocus
        placeholder={t("composer.projectSearch")}
        data-testid="project-picker-search"
        onChange={(e) => {
          setQ(e.target.value);
          setActive(0);
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            onClose();
          }
          if (e.key === "ArrowDown" && shown.length) {
            e.preventDefault();
            setActive((i) => (i + 1) % shown.length);
          }
          if (e.key === "ArrowUp" && shown.length) {
            e.preventDefault();
            setActive((i) => (i <= 0 ? shown.length - 1 : i - 1));
          }
          if (e.key === "Enter" && shown[active]) {
            e.preventDefault();
            onPick(shown[active]);
          }
        }}
      />
      <div className="th-skill-list" role="listbox">
        {shown.length === 0 && <div className="th-skill-empty">{t("composer.projectEmpty")}</div>}
        {shown.map((p, i) => (
          <button
            key={`${p.machineId}/${p.projectId}`}
            type="button"
            role="option"
            aria-selected={i === active}
            className={`th-skill-row ${i === active ? "on" : ""}`}
            data-testid={`project-pick-${p.machineId}-${p.projectId}`}
            onMouseEnter={() => setActive(i)}
            onClick={() => onPick(p)}
          >
            <span className="th-skill-name">{projectMention(p, projects)}</span>
            <span className="th-skill-desc">{p.description || projectMentionLabel(p, projects)}</span>
            <span className="th-skill-src">{p.machineName || p.machineId}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

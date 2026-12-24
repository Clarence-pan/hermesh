import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { filterSkills, type SkillHint } from "@hermesh/core";

/** 从 ＋ 菜单打开的可搜索 skills 列表。 */
export function SkillPicker({ skills, onPick, onClose }: {
  skills: SkillHint[];
  onPick: (skill: SkillHint) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation("thread");
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const shown = useMemo(() => filterSkills(skills, q), [skills, q]);
  return (
    <div className="th-skill-picker" data-testid="skill-picker" role="dialog" aria-label={t("composer.citeSkill")}>
      <input
        className="th-skill-search"
        value={q}
        autoFocus
        placeholder={t("composer.skillSearch")}
        data-testid="skill-picker-search"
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
        {shown.length === 0 && <div className="th-skill-empty">{t("composer.skillEmpty")}</div>}
        {shown.map((s, i) => (
          <button
            key={`${s.name}:${s.path ?? ""}`}
            type="button"
            role="option"
            aria-selected={i === active}
            className={`th-skill-row ${i === active ? "on" : ""}`}
            data-testid={`skill-pick-${s.name}`}
            onMouseEnter={() => setActive(i)}
            onClick={() => onPick(s)}
          >
            <span className="th-skill-name">{s.name}</span>
            <span className="th-skill-desc">{s.description}</span>
            {s.source && <span className="th-skill-src">{t(`composer.skillSource.${s.source}`, { defaultValue: s.source })}</span>}
          </button>
        ))}
      </div>
    </div>
  );
}

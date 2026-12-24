import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { filterSnippets, snippetPreview, type Snippet } from "@hermesh/core";

/** 从 ＋ 菜单打开的可搜索常用语列表。 */
export function SnippetPicker({ snippets, onPick, onClose }: {
  snippets: Snippet[];
  onPick: (snippet: Snippet) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation("thread");
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const shown = useMemo(() => filterSnippets(snippets, q), [snippets, q]);
  return (
    <div className="th-skill-picker" data-testid="snippet-picker" role="dialog" aria-label={t("composer.insertSnippet")}>
      <input
        className="th-skill-search"
        value={q}
        autoFocus
        placeholder={t("composer.snippetSearch")}
        data-testid="snippet-picker-search"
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
        {shown.length === 0 && <div className="th-skill-empty">{t("composer.snippetEmpty")}</div>}
        {shown.map((s, i) => (
          <button
            key={s.slug}
            type="button"
            role="option"
            aria-selected={i === active}
            className={`th-skill-row ${i === active ? "on" : ""}`}
            data-testid={`snippet-pick-${s.slug}`}
            onMouseEnter={() => setActive(i)}
            onClick={() => onPick(s)}
          >
            <span className="th-skill-name">${s.slug}</span>
            <span className="th-skill-desc">{snippetPreview(s.content)}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

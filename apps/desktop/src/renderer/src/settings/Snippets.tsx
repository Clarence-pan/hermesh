import { useState } from "react";
import { useTranslation } from "react-i18next";
import { cleanSnippet, normalizeSlug, snippetPreview, validSlug, type Snippet } from "@hermesh/core";
import { readSnippets, writeSnippets } from "../session/snippetMemory";

type Draft = { slug: string; content: string; index: number | null };

const emptyDraft = (): Draft => ({ slug: "", content: "", index: null });

/** 设置里管理常用语：列表、新增多行编辑、删除。存在本机 localStorage。 */
export function Snippets() {
  const { t } = useTranslation("settings");
  const [list, setList] = useState(readSnippets);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [err, setErr] = useState("");

  const saveList = (next: Snippet[]) => {
    setList(writeSnippets(next));
  };

  const commit = () => {
    if (!draft) return;
    const slug = normalizeSlug(draft.slug);
    if (!validSlug(slug)) {
      setErr(t("snippets.badSlug"));
      return;
    }
    if (!draft.content) {
      setErr(t("snippets.needContent"));
      return;
    }
    const clash = list.findIndex((s, i) => s.slug === slug && i !== draft.index);
    if (clash >= 0) {
      setErr(t("snippets.dupSlug"));
      return;
    }
    const item = cleanSnippet({ slug, content: draft.content });
    if (!item) {
      setErr(t("snippets.badSlug"));
      return;
    }
    const next = draft.index === null ? [...list, item] : list.map((s, i) => (i === draft.index ? item : s));
    saveList(next);
    setDraft(null);
    setErr("");
  };

  return (
    <section className="form snippets-page">
      <h2 className="fhead">{t("snippets.title")}</h2>
      <p className="set-note">{t("snippets.desc")}</p>
      {err && <p className="set-note warn">{err}</p>}
      <div className="fgroup">
        {list.length === 0 && <p className="set-note">{t("snippets.empty")}</p>}
        {list.map((item, i) => (
          <div key={item.slug} className="snippet-row" data-testid={`snippet-row-${item.slug}`}>
            <div className="ft">
              <div className="fn">${item.slug}</div>
              <div className="fdesc">{snippetPreview(item.content)}</div>
            </div>
            <button type="button" className="btn" data-testid={`snippet-edit-${item.slug}`} onClick={() => (setErr(""), setDraft({ slug: item.slug, content: item.content, index: i }))}>{t("snippets.edit")}</button>
            <button type="button" className="btn" data-testid={`snippet-delete-${item.slug}`} onClick={() => saveList(list.filter((_, j) => j !== i))}>{t("snippets.delete")}</button>
          </div>
        ))}
      </div>
      <div className="set-acts">
        <button type="button" className="btn" data-testid="snippet-add" onClick={() => (setErr(""), setDraft(emptyDraft()))}>{t("snippets.add")}</button>
      </div>
      {draft && (
        <div className="fgroup snippet-edit" data-testid="snippet-editor">
          <label className="frow">
            <span className="ft">{t("snippets.slug")}</span>
            <input value={draft.slug} placeholder={t("snippets.slugHint")} data-testid="snippet-slug" onChange={(e) => setDraft({ ...draft, slug: e.target.value })} />
          </label>
          <label className="snippet-content">
            <span>{t("snippets.content")}</span>
            <textarea value={draft.content} rows={6} placeholder={t("snippets.contentHint")} data-testid="snippet-content" onChange={(e) => setDraft({ ...draft, content: e.target.value })} />
          </label>
          <div className="set-acts">
            <button type="button" className="btn" onClick={() => (setDraft(null), setErr(""))}>{t("cancel")}</button>
            <button type="button" className="btn primary" data-testid="snippet-save" onClick={commit}>{t("snippets.save")}</button>
          </div>
        </div>
      )}
    </section>
  );
}

import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { Icon } from "./icons";
import {
  SOURCE_ANNOT_COLLAPSE,
  addOrFocusAnnotation,
  clipComment,
  relativeSourcePath,
  snapshotLine,
  type SourceAnnotPart,
  type SourceAnnotRecord,
} from "./sourceAnnotations";
import "./her/preview/preview.css";
import "./styles/quoting.css";

type Pop = { id: string; x: number; y: number };

type Store = {
  session: string;
  path: string;
  folder: string;
  parts: SourceAnnotPart[];
  pop: Pop | null;
};

const empty: Store = { session: "", path: "", folder: "", parts: [], pop: null };
let state: Store = empty;
const listeners = new Set<() => void>();
let seq = 0;

function emit() {
  listeners.forEach((l) => l());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function sourceAnnotateState() {
  return state;
}

export function useSourceAnnotate() {
  return useSyncExternalStore(subscribe, sourceAnnotateState);
}

export function bindSourceAnnotate(session: string) {
  if (state.session === session) return;
  state = { ...empty, session };
  emit();
}

/** 当前源码视图对应的文件；切换文件时标注列表仍留在本会话。 */
export function setSourceAnnotateFile(path: string, folder = "") {
  const next = relativeSourcePath(path, folder);
  if (state.path === next && state.folder === folder) return;
  state = { ...state, path: next, folder };
  emit();
}

export function clickSourceLine(line: number, text: string, x: number, y: number) {
  if (!state.path || line < 1) return;
  const next = addOrFocusAnnotation(state.parts, { path: state.path, line, text: snapshotLine(text) }, `s${++seq}`);
  state = { ...state, parts: next.list, pop: { id: next.id, x, y } };
  emit();
}

export function updateSourceAnnotation(id: string, comment: string) {
  state = { ...state, parts: state.parts.map((p) => (p.id === id ? { ...p, comment: clipComment(comment) } : p)) };
  emit();
}

export function removeSourceAnnotation(id: string) {
  state = { ...state, parts: state.parts.filter((p) => p.id !== id), pop: state.pop?.id === id ? null : state.pop };
  emit();
}

export function closeSourceAnnotPopover() {
  if (!state.pop) return;
  state = { ...state, pop: null };
  emit();
}

export function restoreSourceAnnotations(parts: SourceAnnotPart[]) {
  state = { ...state, parts, pop: null };
  emit();
}

export function takeSourceAnnotations() {
  const parts = state.parts;
  state = { ...state, parts: [], pop: null };
  emit();
  return parts;
}

export function annotatedLines(path: string) {
  return state.parts.filter((p) => p.path === path).map((p) => p.line);
}

function SourceAnnotPopover() {
  const { t } = useTranslation("session");
  const s = useSourceAnnotate();
  const part = s.pop ? s.parts.find((p) => p.id === s.pop!.id) : undefined;
  const card = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLTextAreaElement>(null);
  const [place, setPlace] = useState({ left: 12, top: 12 });
  const [note, setNote] = useState(part?.comment ?? "");
  useEffect(() => {
    setNote(part?.comment ?? "");
  }, [part?.id, part?.comment]);
  useLayoutEffect(() => {
    if (!s.pop || !card.current) return;
    const r = card.current.getBoundingClientRect();
    const left = Math.min(Math.max(s.pop.x - r.width / 2, 12), innerWidth - r.width - 12);
    const top = s.pop.y + 8 + r.height > innerHeight - 12 ? Math.max(12, s.pop.y - r.height - 8) : s.pop.y + 8;
    setPlace({ left, top });
  }, [s.pop, part?.id]);
  useEffect(() => {
    if (!part) return;
    field.current?.focus();
    const el = card.current;
    if (!el) return;
    const outside = (e: MouseEvent) => !el.contains(e.target as Node) && closeSourceAnnotPopover();
    document.addEventListener("mousedown", outside, true);
    return () => document.removeEventListener("mousedown", outside, true);
  }, [part]);
  if (!s.pop || !part) return null;
  const save = () => {
    updateSourceAnnotation(part.id, note.trim());
    closeSourceAnnotPopover();
  };
  const key = (e: KeyboardEvent) => {
    if (e.key === "Escape") return (e.preventDefault(), closeSourceAnnotPopover());
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) return (e.preventDefault(), save());
  };
  return createPortal(
    <div className="qpop" ref={card} role="dialog" aria-label={t("files.sourceAnnotComment")} data-testid="source-annotate-pop" style={place}>
      <div className="qpop-words">
        {part.path}:{part.line}
        {"\n"}
        {part.text}
      </div>
      <textarea
        ref={field}
        rows={2}
        value={note}
        placeholder={t("files.sourceAnnotComment")}
        aria-label={t("files.sourceAnnotComment")}
        data-testid="source-annotate-comment"
        onChange={(e) => setNote(e.target.value)}
        onKeyDown={key}
      />
      <div className="qpop-act">
        <button className="btn" data-testid="source-annotate-cancel" onClick={() => closeSourceAnnotPopover()}>
          {t("files.sourceAnnotCancel")}
        </button>
        <button className="btn primary" data-testid="source-annotate-save" onClick={save}>
          {t("files.sourceAnnotSave")}
        </button>
      </div>
    </div>,
    document.body,
  );
}

export function SourceAnnotateDraft() {
  const { t } = useTranslation("session");
  const s = useSourceAnnotate();
  const [open, setOpen] = useState(false);
  const many = s.parts.length > SOURCE_ANNOT_COLLAPSE;
  useEffect(() => {
    if (!many) setOpen(false);
  }, [many]);
  if (!s.parts.length) return <SourceAnnotPopover />;
  const last = s.parts[s.parts.length - 1]!;
  const files = new Set(s.parts.map((p) => p.path)).size;
  const summary = files > 1 ? `${files} · ${last.path}:${last.line}` : `${last.path}:${last.line}`;
  const chips = (
    <div className={`source-ann-list${many ? " scroll" : ""}`} data-testid="source-annotate-tray">
      {s.parts.map((p) => (
        <div className="source-ann-card" key={p.id} data-testid="source-annotate-card">
          <div className="source-ann-top">
            <b className="source-ann-path" title={`${p.path}:${p.line}`}>
              {p.path}:{p.line}
            </b>
            <code className="source-ann-snap" title={p.text}>
              {p.text || " "}
            </code>
            <button type="button" className="source-ann-x" aria-label={t("files.sourceAnnotRemove")} title={t("files.sourceAnnotRemove")} data-testid="source-annotate-remove" onClick={() => removeSourceAnnotation(p.id)}>
              <Icon name="x" />
            </button>
          </div>
          <input
            className="source-ann-note"
            value={p.comment}
            placeholder={t("files.sourceAnnotComment")}
            aria-label={t("files.sourceAnnotComment")}
            data-testid="source-annotate-note"
            onChange={(e) => updateSourceAnnotation(p.id, e.target.value)}
          />
        </div>
      ))}
    </div>
  );
  return (
    <>
      {many && !open ? (
        <button className="source-ann-bar" data-testid="source-annotate-summary" onClick={() => setOpen(true)}>
          <Icon name="mark" className="qmark-i" />
          <b>{t("files.sourceAnnotCount", { count: s.parts.length })}</b>
          <span>{summary}</span>
          <Icon name="chevD" className="source-ann-chev" />
        </button>
      ) : (
        <div className="source-ann-panel">
          {many && (
            <div className="source-ann-h">
              <span>{t("files.sourceAnnotCount", { count: s.parts.length })}</span>
              <button type="button" data-testid="source-annotate-collapse" onClick={() => setOpen(false)}>
                {t("files.sourceAnnotCollapse")}
              </button>
            </div>
          )}
          {chips}
        </div>
      )}
      <SourceAnnotPopover />
    </>
  );
}

export function SourceAnnotateCards({ record }: { record: SourceAnnotRecord }) {
  return (
    <div className="source-ann-sent" data-testid="source-annotate-sent">
      {record.annotations.map((a) => (
        <div className="source-ann-sent-i" key={a.n} data-testid="source-annotate-sent-card">
          <code className="source-ann-tag">
            {a.path}:{a.line}
          </code>
          <code className="source-ann-quote">{a.text}</code>
          {a.comment ? <p className="source-ann-cmt">{a.comment}</p> : null}
        </div>
      ))}
    </div>
  );
}

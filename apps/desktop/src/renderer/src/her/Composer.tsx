import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { openPictureLightbox } from "../session/files/ImageLightbox";
import { Icon } from "../icons";
import { ComposerInput, type ComposerInsertHandle } from "./ComposerInput";
import { VoiceMic } from "../voice/VoiceMic";
import { usePane, usePaneActive } from "../split/pane";
import { addAttachments, fromFiles, PASTE_TEXT_MAX, pastedAttachments, pickFiles, withPasted, type Attachment } from "./attachments";
import { MenuButton } from "./menus";
import { SkillPicker } from "../session/SkillPicker";
import { SkillSuggest, skillSuggestKeys } from "../session/SkillSuggest";
import { SnippetPicker } from "../session/SnippetPicker";
import { SnippetSuggest } from "../session/SnippetSuggest";
import { ProjectPicker } from "../session/ProjectPicker";
import { ProjectSuggest } from "../session/ProjectSuggest";
import { useProjectRefs } from "../session/useProjectRefs";
import { useSnippets } from "../session/useSnippets";
import { expandSnippet, filterProjectMentions, filterSlashHints, filterSnippets, insertMention, insertProjectMention, insertSnippet, projectMention, projectQuery, skillMention, slashQuery, snippetQuery, turnsFromTranscript, type ProjectRef, type SkillHint, type SlashHint, type Snippet } from "@hermesh/core";
import { useHerSkills } from "./herSkills";

/**
 * Where the owner writes to an assistant: one line while empty, "+", the text and Send, growing with what is
 * written. ↩ sends, ⇧↩ breaks the line, nothing is sent while an input method
 * composes. What is attached shows as tiles above the text; files dragged
 * anywhere over the window come here. Words pasted too long for the box are
 * attached as a file of them (attachments.ts), which a click puts back as
 * words while it is short enough. An approval, or a card that says what
 * waits, sits above it. While nothing can be sent (no model yet), nothing is
 * written either.
 */
export function Composer({ above, onHeight, value, onChange, onAsText, onSend, placeholder, canSend = true, attachments, onAttachments, quoted, sendsAlone = false, onUnquote, skillCwd = "", skillSession = "", voiceTurns = [] }: {
  above?: ReactNode;
  onHeight: (h: number) => void;
  value: string;
  onChange: (v: string) => void;
  /** A file of pasted words back into the box: the words and what stays attached, changed together. */
  onAsText: (v: string, attachments: Attachment[]) => void;
  onSend: () => void;
  placeholder: string;
  canSend?: boolean;
  attachments: Attachment[];
  onAttachments: (a: Attachment[]) => void;
  /** What the message replies to (docs/her-reply.md), above the text: × or Esc takes it away. */
  /** What the message replies to or marks (docs/message-select-reply.md §4), above the text: QuotesTray. */
  quoted?: ReactNode;
  /** Marks are a message by themselves: Send with no words. */
  sendsAlone?: boolean;
  /** Esc takes a lone reply away. */
  onUnquote?: () => void;
  /** 当前会话目录，传给 skills/list 以便带上项目级 skills。 */
  skillCwd?: string;
  skillSession?: string;
  /** Her 对话最近几轮，供语音识别带上下文。 */
  voiceTurns?: { kind: string; text?: string }[];
}) {
  const { t } = useTranslation("her");
  const area = useRef<HTMLDivElement>(null);
  const insert = useRef<ComposerInsertHandle>(null);
  const col = useRef<HTMLDivElement>(null);
  // What is attached now, for a paste or a drop whose files are read a moment later.
  const latest = useRef({ attachments, onAttachments });
  latest.current = { attachments, onAttachments };
  const attach = (more: Attachment[]) => {
    if (!more.length) return;
    latest.current.onAttachments(addAttachments(latest.current.attachments, more));
    area.current?.focus();
  };
  const dropping = useFileDrop((files) => void fromFiles(files).then(attach));
  const ready = canSend && (value.trim() !== "" || attachments.length > 0 || sendsAlone);
  const skills = useHerSkills(skillCwd, skillSession);
  const snippets = useSnippets();
  const projects = useProjectRefs();
  const [pickingSkills, setPickingSkills] = useState(false);
  const [pickingSnippets, setPickingSnippets] = useState(false);
  const [pickingProjects, setPickingProjects] = useState(false);
  const [slashIndex, setSlashIndex] = useState(0);
  const [slashClosed, setSlashClosed] = useState(false);
  const [caret, setCaret] = useState(value.length);
  const [restoreCaret, setRestoreCaret] = useState<number | undefined>(undefined);
  const [snippetIndex, setSnippetIndex] = useState(0);
  const [snippetClosed, setSnippetClosed] = useState(false);
  const [projectIndex, setProjectIndex] = useState(0);
  const [projectClosed, setProjectClosed] = useState(false);
  const q = slashQuery(value);
  const slashHints: SlashHint[] = q === null || slashClosed ? [] : filterSlashHints(
    skills.map((s) => ({ label: s.name, desc: s.description, kind: "skill" as const, mention: skillMention("her", s.name), source: s.source })),
    q,
  );
  const slashOpen = slashHints.length > 0;
  const dollar = snippetQuery(value, caret);
  const snippetHits = !slashOpen && dollar && !snippetClosed ? filterSnippets(snippets, dollar.query) : [];
  const snippetOpen = snippetHits.length > 0;
  const snippetActive = snippetHits.length ? Math.min(snippetIndex, snippetHits.length - 1) : 0;
  const dollarStart = dollar?.start ?? -1;
  const dollarQuery = dollar?.query ?? "";
  const at = !slashOpen && !snippetOpen ? projectQuery(value, caret) : null;
  const projectHits = at && !projectClosed ? filterProjectMentions(projects, at.query) : [];
  const projectOpen = projectHits.length > 0;
  const projectActive = projectHits.length ? Math.min(projectIndex, projectHits.length - 1) : 0;
  const atStart = at?.start ?? -1;
  const atQuery = at?.query ?? "";
  useEffect(() => {
    setSlashIndex(0);
    if (q === null) setSlashClosed(false);
  }, [q, value]);
  useEffect(() => {
    setSnippetIndex(0);
    if (dollarStart < 0) setSnippetClosed(false);
  }, [dollarStart, dollarQuery]);
  useEffect(() => {
    setProjectIndex(0);
    if (atStart < 0) setProjectClosed(false);
  }, [atStart, atQuery]);
  useEffect(() => {
    if (restoreCaret === undefined) return;
    setRestoreCaret(undefined);
  }, [value, restoreCaret]);
  const citeSkill = (skill: SkillHint) => {
    onChange(insertMention(value, skillMention("her", skill.name)));
    setPickingSkills(false);
    area.current?.focus();
  };
  const putProject = (project: ProjectRef, replaceAt: boolean) => {
    const mention = projectMention(project, projects);
    const next = replaceAt && at
      ? insertProjectMention(value, at.start, caret, mention)
      : insertProjectMention(value, caret, caret, mention);
    setRestoreCaret(next.caret);
    setCaret(next.caret);
    onChange(next.text);
    setPickingProjects(false);
    setProjectClosed(true);
    area.current?.focus();
  };
  const putSnippet = (snippet: Snippet, replaceDollar: boolean) => {
    const next = replaceDollar && dollar
      ? expandSnippet(value, dollar.start, caret, snippet.content)
      : insertSnippet(value, caret, snippet.content);
    setRestoreCaret(next.caret);
    setCaret(next.caret);
    onChange(next.text);
    setPickingSnippets(false);
    setSnippetClosed(true);
    area.current?.focus();
  };
  const active = usePaneActive();
  useEffect(() => {
    if (active.current && !(document.activeElement instanceof HTMLInputElement)) area.current?.focus();
  }, [active]);
  useEffect(() => {
    const el = col.current;
    if (!el) return;
    const ro = new ResizeObserver(() => onHeight(el.offsetHeight));
    ro.observe(el);
    return () => {
      ro.disconnect();
      onHeight(0);
    };
  }, [onHeight]);
  return (
    <div className="cmp-zone">
      <div className="cmp-col" ref={col}>
        {above}
        <div
          className={`cmp ${dropping ? "dropping" : ""}`}
          onMouseDown={(e) => e.target instanceof HTMLElement && e.target.matches(".cmp,.cmp-row,.cmp-att,.cmp-q,.cmp-q-t,.cmp-q-t *") && (e.preventDefault(), area.current?.focus())}
          onPasteCapture={(e) => {
            const got = pastedAttachments(e.clipboardData);
            if (!got) return;
            e.preventDefault();
            e.stopPropagation();
            void got.then(attach);
          }}
        >
          {dropping && (
            <div className="cmp-drop" aria-hidden="true">
              <b>{t("composer.dropTitle")}</b>
              <span className="cmp-drop-hint">{t("composer.dropHint")}</span>
            </div>
          )}
          {quoted}
          {slashOpen && (
            <SkillSuggest
              items={slashHints}
              active={slashIndex}
              onActive={setSlashIndex}
              onPick={(item) => {
                onChange(insertMention(value, item.mention));
                setSlashClosed(true);
                area.current?.focus();
              }}
              onClose={() => setSlashClosed(true)}
            />
          )}
          {pickingSkills && <SkillPicker skills={skills} onPick={citeSkill} onClose={() => setPickingSkills(false)} />}
          {pickingSnippets && <SnippetPicker snippets={snippets} onPick={(s) => putSnippet(s, false)} onClose={() => setPickingSnippets(false)} />}
          {pickingProjects && <ProjectPicker projects={projects} onPick={(p) => putProject(p, false)} onClose={() => setPickingProjects(false)} />}
          {snippetOpen && <SnippetSuggest items={snippetHits} active={snippetActive} onActive={setSnippetIndex} onPick={(s) => putSnippet(s, true)} onClose={() => setSnippetClosed(true)} />}
          {projectOpen && <ProjectSuggest items={projectHits} all={projects} active={projectActive} onActive={setProjectIndex} onPick={(p) => putProject(p, true)} onClose={() => setProjectClosed(true)} />}
          {attachments.length > 0 && (
            <div className="cmp-att">
              {attachments.map((a, i) => {
                const others = attachments.filter((_, j) => j !== i);
                const asText = a.kind === "text" && a.text.length <= PASTE_TEXT_MAX;
                return (
                  <Tile
                    key={a.path}
                    name={a.name}
                    src={a.kind === "image" ? `data:${a.mime_type};base64,${a.data}` : undefined}
                    meta={a.kind === "text" ? t(asText ? "composer.pastedAsText" : "composer.pasted", { n: a.text.length.toLocaleString() }) : undefined}
                    label={asText ? t("composer.asText") : undefined}
                    onOpen={asText ? () => (onAsText(withPasted(value, a.text), others), area.current?.focus()) : undefined}
                    onRemove={() => (onAttachments(others), area.current?.focus())}
                  />
                );
              })}
            </div>
          )}
          <div className="cmp-row">
            <MenuButton className="cmp-plus" title={t("composer.addFiles")} label={<Icon name="plus" />} disabled={!canSend} testid="her-composer-plus">
              {(close) => (
                <div className="th-modes" data-testid="her-composer-plus-menu">
                  <button className="mi" role="menuitem" data-testid="her-composer-attach" onClick={() => (close(), void pickFiles().then(attach))}>
                    <span>{t("composer.addAttachment")}</span>
                  </button>
                  <button className="mi" role="menuitem" data-testid="her-composer-cite-skill" onClick={() => (close(), setPickingSkills(true))}>
                    <span>{t("composer.citeSkill")}</span>
                  </button>
                  <button className="mi" role="menuitem" data-testid="her-composer-cite-project" onClick={() => (close(), setPickingProjects(true))}>
                    <span>{t("composer.citeProject")}</span>
                  </button>
                  <button className="mi" role="menuitem" data-testid="her-composer-insert-snippet" onClick={() => (close(), setPickingSnippets(true))}>
                    <span>{t("composer.insertSnippet")}</span>
                  </button>
                </div>
              )}
            </MenuButton>
            <ComposerInput
              ref={area}
              insertRef={insert}
              value={value}
              disabled={!canSend}
              placeholder={placeholder}
              label={t("composer.label")}
              caret={restoreCaret}
              onCaret={setCaret}
              onChange={onChange}
              onKeyDown={(e) => {
                if (skillSuggestKeys(e, slashOpen, slashHints.length, slashIndex, setSlashIndex, () => {
                  const item = slashHints[slashIndex];
                  if (!item) return;
                  onChange(insertMention(value, item.mention));
                  setSlashClosed(true);
                }, () => setSlashClosed(true))) return;
                if (skillSuggestKeys(e, snippetOpen, snippetHits.length, snippetActive, setSnippetIndex, () => {
                  const item = snippetHits[snippetActive];
                  if (item) putSnippet(item, true);
                }, () => setSnippetClosed(true))) return;
                if (skillSuggestKeys(e, projectOpen, projectHits.length, projectActive, setProjectIndex, () => {
                  const item = projectHits[projectActive];
                  if (item) putProject(item, true);
                }, () => setProjectClosed(true))) return;
                if (e.key === "Escape" && onUnquote && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  onUnquote?.();
                  return;
                }
                // ⌘↩ is an approval's (Approval.tsx), not Send.
                if (e.key !== "Enter" || e.shiftKey || e.altKey || e.metaKey || e.ctrlKey || e.nativeEvent.isComposing) return;
                e.preventDefault();
                if (ready) onSend();
              }}
            />
            <VoiceMic
              insert={(text) => insert.current?.insertAtCaret(text)}
              context={() => ({
                includeMeta: true,
                includeTurns: true,
                glossary: [],
                agent: "her",
                workspace: skillCwd,
                skills: skills.map((s) => s.name),
                turns: turnsFromTranscript(voiceTurns),
              })}
            />
            <button className="send" disabled={!ready} onClick={onSend} title={t("composer.send")} aria-label={t("composer.send")}>
              <Icon name="arrowUp" />
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

/**
 * Files dragged over the window: true while they are, so the composer shows it takes them; dropped
 * anywhere in the window, they go to `drop` (the window would otherwise open the file in itself).
 * While split, to the pane they are over, or the current one from beside the panes.
 * `within`: a composer of its own inside the page (the side chat's) takes only those over it, and the page's the rest.
 */
export function useFileDrop(drop: (files: File[]) => void, within?: ".side-chat"): boolean {
  const [over, setOver] = useState(false);
  const latest = useRef(drop);
  latest.current = drop;
  const now = usePane();
  const pane = useRef(now);
  pane.current = now;
  useEffect(() => {
    let depth = 0;
    const mine = (e: DragEvent) => {
      const over = (e.target as Element).closest?.(".side-chat");
      if (within || over) return Boolean(within && over);
      const { split, active, root } = pane.current;
      if (!split) return true;
      const at = (e.target as Element).closest?.(".pane");
      return at ? at === root.current : active;
    };
    const files = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");
    const enter = (e: DragEvent) => {
      if (!files(e)) return;
      depth += 1;
      setOver(mine(e));
    };
    const move = (e: DragEvent) => {
      if (!files(e)) return;
      e.preventDefault();
      e.dataTransfer!.dropEffect = "copy";
      setOver(mine(e));
    };
    const leave = (e: DragEvent) => {
      if (!files(e)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setOver(false);
    };
    const put = (e: DragEvent) => {
      if (!files(e)) return;
      e.preventDefault();
      depth = 0;
      setOver(false);
      if (mine(e)) latest.current([...e.dataTransfer!.files]);
    };
    window.addEventListener("dragenter", enter);
    window.addEventListener("dragover", move);
    window.addEventListener("dragleave", leave);
    window.addEventListener("drop", put);
    return () => {
      window.removeEventListener("dragenter", enter);
      window.removeEventListener("dragover", move);
      window.removeEventListener("dragleave", leave);
      window.removeEventListener("drop", put);
    };
  }, [within]);
  return over;
}

/** A file type's family, for its badge's colour. */
const families: [string, RegExp][] = [
  ["pdf", /^pdf$/],
  ["word", /^(docx?|rtf|odt|pages)$/],
  ["sheet", /^(xlsx?|xlsm|csv|tsv|ods|numbers)$/],
  ["slide", /^(pptx?|odp|key)$/],
  ["image", /^(png|jpe?g|gif|webp|svg|heic|bmp|ico|tiff?)$/],
  ["media", /^(mp3|m4a|wav|aac|flac|mp4|mov|m4v|avi|mkv|webm)$/],
  ["archive", /^(zip|rar|7z|tar|gz|dmg|pkg)$/],
  ["text", /^(md|markdown|txt|log|epub)$/],
  ["code", /^(js|jsx|ts|tsx|py|rs|go|java|kt|swift|c|cc|cpp|h|hpp|cs|rb|php|sh|zsh|json|ya?ml|toml|xml|html?|css|scss|sql|lua)$/],
];

/** A small page in the file type's colour with its extension on it. */
function FileBadge({ name }: { name: string }) {
  const ext = (/\.([A-Za-z0-9]{1,6})$/.exec(name)?.[1] ?? "").toLowerCase();
  const family = families.find(([, re]) => re.test(ext))?.[0] ?? "other";
  return (
    <span className={`tile-badge f-${family}`} aria-hidden>
      <Icon name="doc" />
      <b>{ext.slice(0, 4) || "FILE"}</b>
    </span>
  );
}

/**
 * One attachment, the same in the composer and in the conversation: a picture shows itself and opens
 * large over the window (or as `onOpen` says, when given); a file shows its name and type (or `meta`),
 * and opens as `onOpen` says: saved to Downloads, or, with `views`, shown over the window, or as `label` says.
 */
export function Tile({ name, src, meta, views, label, onOpen, onRemove, onContextMenu }: {
  name: string;
  /** A picture's data URL. */
  src?: string;
  /** A file's second line instead of its type. */
  meta?: string;
  views?: boolean;
  /** What `onOpen` does, when it neither saves nor shows the file. */
  label?: string;
  onOpen?: () => void;
  onRemove?: () => void;
  onContextMenu?: (e: MouseEvent) => void;
}) {
  const { t } = useTranslation("her");
  const dot = name.lastIndexOf(".");
  const ext = /\.([A-Za-z0-9]{1,6})$/.exec(name)?.[1]?.toUpperCase() ?? "";
  return (
    <div className={`tile ${src ? "img" : "file"}`} title={label ?? name} onContextMenu={onContextMenu}>
      <button className={`tile-open ${src || onOpen ? "" : "inert"}`} onClick={() => (src && !onOpen ? openPictureLightbox([{ src, name }], 0) : onOpen?.())} aria-label={label ?? (src || views ? t("composer.view", { name }) : (onOpen ? t("files.save", { name }) : name))}>
        {src ? (
          <img src={src} alt="" />
        ) : (
          <>
            <FileBadge name={name} />
            <span className="tile-text">
              <span className="tile-name">
                <span className="tile-stem">{dot > 0 ? name.slice(0, dot) : name}</span>
                {dot > 0 && <span className="tile-ext">{name.slice(dot)}</span>}
              </span>
              {(meta ?? ext) && <span className="tile-kind">{meta ?? ext}</span>}
            </span>
          </>
        )}
      </button>
      {onRemove && (
        <button className="tile-x" aria-label={t("composer.remove", { name })} onClick={onRemove}>
          <Icon name="x" />
        </button>
      )}
    </div>
  );
}


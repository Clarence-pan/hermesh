import { useEffect, useImperativeHandle, useRef, type KeyboardEvent, type Ref } from "react";
import {
  $createParagraphNode,
  $getRoot,
  $getSelection,
  $isElementNode,
  $isLineBreakNode,
  $isRangeSelection,
  $isTextNode,
  $setSelection,
  CLEAR_HISTORY_COMMAND,
  COMMAND_PRIORITY_HIGH,
  KEY_ENTER_COMMAND,
  SKIP_DOM_SELECTION_TAG,
  type LexicalNode,
} from "lexical";
import { LexicalComposer } from "@lexical/react/LexicalComposer";
import { useLexicalComposerContext } from "@lexical/react/LexicalComposerContext";
import { ContentEditable } from "@lexical/react/LexicalContentEditable";
import { LexicalErrorBoundary } from "@lexical/react/LexicalErrorBoundary";
import { HistoryPlugin } from "@lexical/react/LexicalHistoryPlugin";
import { OnChangePlugin } from "@lexical/react/LexicalOnChangePlugin";
import { PlainTextPlugin } from "@lexical/react/LexicalPlainTextPlugin";

/**
 * The text of a composer (Her's and a session's): a Lexical editor, so that the box can hold more than characters
 * later (a mention, a file as a chip). For now it is plain text and used as a textarea is: `value` in, `onChange`
 * out, growing with what is written. `onKeyDown` sees a key before the editor does; a key it prevents, the editor
 * leaves alone.
 */
export type ComposerInsertHandle = { insertAtCaret: (text: string) => void };

export function ComposerInput({ ref, insertRef, value, onChange, onKeyDown, placeholder, label, disabled = false, testId, caret, onCaret }: {
  /** The editable element: `focus()` puts the caret back where it was, or at the end of words put there since. */
  ref?: Ref<HTMLDivElement>;
  /** 语音识别结果插到当前光标处。 */
  insertRef?: Ref<ComposerInsertHandle>;
  value: string;
  onChange: (v: string) => void;
  onKeyDown?: (e: KeyboardEvent<HTMLDivElement>) => void;
  placeholder: string;
  label: string;
  disabled?: boolean;
  testId?: string;
  /** 外部改写文本后要把光标放到的位置；不传则落到末尾。 */
  caret?: number;
  onCaret?: (offset: number) => void;
}) {
  return (
    <LexicalComposer initialConfig={{ namespace: "composer", editable: !disabled, editorState: () => $setText(value, false), onError: (e) => console.error(e) }}>
      <div className="cmp-ed">
        <PlainTextPlugin
          contentEditable={
            <ContentEditable
              ref={ref}
              className="cmp-in"
              aria-label={label}
              aria-disabled={disabled || undefined}
              aria-placeholder={placeholder}
              placeholder={<div className="cmp-ph" aria-hidden="true">{placeholder}</div>}
              spellCheck={false}
              data-testid={testId}
              onKeyDownCapture={onKeyDown}
            />
          }
          ErrorBoundary={LexicalErrorBoundary}
        />
      </div>
      <HistoryPlugin />
      <Value value={value} onChange={onChange} disabled={disabled} caret={caret} onCaret={onCaret} />
      <InsertAtCaret insertRef={insertRef} />
    </LexicalComposer>
  );
}

/** 当前折叠选区在纯文本里的偏移；没有选区时当作末尾。 */
function $caretOffset(): number {
  const selection = $getSelection();
  const root = $getRoot();
  const full = root.getTextContent();
  if (!$isRangeSelection(selection)) return full.length;
  const anchor = selection.anchor;
  const target = anchor.getNode();
  let offset = 0;
  let found = false;
  const walk = (node: LexicalNode) => {
    if (found) return;
    if (node === target) {
      if ($isTextNode(node)) offset += anchor.offset;
      else if ($isElementNode(node)) {
        const kids = node.getChildren();
        for (let i = 0; i < anchor.offset && i < kids.length; i++) offset += kids[i]!.getTextContentSize();
      }
      found = true;
      return;
    }
    if ($isElementNode(node) && node.isParentOf(target)) {
      for (const child of node.getChildren()) walk(child);
      return;
    }
    offset += node.getTextContentSize();
  };
  for (const child of root.getChildren()) walk(child);
  return found ? offset : full.length;
}

/** 把折叠光标放到纯文本偏移处。 */
function $setCaret(offset: number) {
  const root = $getRoot();
  let left = Math.max(0, offset);
  const walk = (node: LexicalNode): boolean => {
    if ($isTextNode(node) || $isLineBreakNode(node)) {
      const size = node.getTextContentSize();
      if (left <= size) {
        if ($isTextNode(node)) node.select(left, left);
        else node.selectNext(0, 0);
        return true;
      }
      left -= size;
      return false;
    }
    if ($isElementNode(node)) {
      for (const child of node.getChildren()) if (walk(child)) return true;
    }
    return false;
  };
  if (!walk(root)) root.selectEnd();
}

/** The editor's text as these words, the caret after them; without `caret` it has none yet (one would take the focus as the box appears). */
function $setText(text: string, caret: boolean | number = true) {
  const paragraph = $createParagraphNode();
  $getRoot().clear().append(paragraph);
  paragraph.select().insertRawText(text);
  if (caret === false) $setSelection(null);
  else if (typeof caret === "number") $setCaret(caret);
}

/** 把识别出的文字插到 Lexical 当前选区。 */
function InsertAtCaret({ insertRef }: { insertRef?: Ref<ComposerInsertHandle> }) {
  const [editor] = useLexicalComposerContext();
  useImperativeHandle(insertRef, () => ({
    insertAtCaret(text: string) {
      if (!text) return;
      editor.update(() => {
        const selection = $getSelection();
        if ($isRangeSelection(selection)) selection.insertText(text);
        else $getRoot().selectEnd().insertText(text);
      });
      editor.focus();
    },
  }), [editor]);
  return null;
}

/** Keeps the editor and `value` the same, and its keys and focus a textarea's. */
function Value({ value, onChange, disabled, caret, onCaret }: { value: string; onChange: (v: string) => void; disabled: boolean; caret?: number; onCaret?: (offset: number) => void }) {
  const [editor] = useLexicalComposerContext();
  /** The words the editor holds. */
  const held = useRef(value);
  const caretRef = useRef(caret);
  caretRef.current = caret;
  const onCaretRef = useRef(onCaret);
  onCaretRef.current = onCaret;
  useEffect(() => editor.setEditable(!disabled), [editor, disabled]);
  // Words put there from outside (sent and emptied, a draft, a file of pasted words back as words). Not focused, the
  // editor's selection stays out of the page's, or it would take the focus; undo does not go back past them.
  useEffect(() => {
    if (value === held.current) return;
    held.current = value;
    const focused = editor.getRootElement()?.contains(document.activeElement) ?? false;
    editor.update(() => $setText(value, caretRef.current ?? true), focused ? undefined : { tag: SKIP_DOM_SELECTION_TAG });
    editor.dispatchCommand(CLEAR_HISTORY_COMMAND, undefined);
  }, [editor, value]);
  useEffect(() => {
    // ↩ the composer took (Send), or with ⌘ or Ctrl (an approval's, Steer): no line break.
    const enter = editor.registerCommand(KEY_ENTER_COMMAND, (e) => e !== null && (e.defaultPrevented || e.metaKey || e.ctrlKey), COMMAND_PRIORITY_HIGH);
    // Focused by the app or the keyboard (not a click, which puts the caret itself): the caret where the editor has it.
    let pointer = false;
    const down = () => {
      pointer = true;
      requestAnimationFrame(() => (pointer = false));
    };
    const focus = () => {
      if (pointer) return;
      editor.update(() => {
        const selection = $getSelection();
        if (selection) selection.dirty = true;
        else $getRoot().selectEnd();
      });
    };
    // 纯文本。浏览器把 Cmd/Ctrl+B 当成加粗；组字时页面不拦 keydown，这里只取消 formatBold。
    const stopBold = (e: Event) => {
      if (e instanceof InputEvent && e.inputType === "formatBold") e.preventDefault();
    };
    const listen = editor.registerRootListener((root, was) => {
      was?.removeEventListener("pointerdown", down, true);
      was?.removeEventListener("focus", focus);
      was?.removeEventListener("beforeinput", stopBold);
      root?.addEventListener("pointerdown", down, true);
      root?.addEventListener("focus", focus);
      root?.addEventListener("beforeinput", stopBold);
    });
    const caretListen = editor.registerUpdateListener(({ editorState }) => {
      editorState.read(() => onCaretRef.current?.($caretOffset()));
    });
    return () => {
      enter();
      listen();
      caretListen();
    };
  }, [editor]);
  return (
    <OnChangePlugin
      ignoreSelectionChange
      onChange={(state) => {
        const text = state.read(() => $getRoot().getTextContent());
        if (text === held.current) return;
        held.current = text;
        onChange(text);
      }}
    />
  );
}

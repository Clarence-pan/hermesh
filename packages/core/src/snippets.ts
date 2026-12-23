/** 常用语：短指令模板的 slug 校验、`$` 唤起与展开。不适合做成 Skill 的几句话走这里。 */

import { fuzzyMatch } from "./skills";

export type Snippet = {
  slug: string;
  content: string;
};

export type SnippetHit = {
  start: number;
  query: string;
};

const SLUG_CHAR = /[\p{L}\p{N}_-]/u;
const SLUG_OK = /^[\p{L}\p{N}_-]+$/u;

/** 去掉首尾空白和多余的 `$` 前缀。 */
export function normalizeSlug(raw: string): string {
  return raw.trim().replace(/^\$+/, "").trim();
}

export function validSlug(slug: string): boolean {
  return SLUG_OK.test(slug);
}

/** 保存前整理一条常用语；slug 非法或正文为空则丢掉。 */
export function cleanSnippet(raw: { slug?: string; content?: string }): Snippet | null {
  const slug = normalizeSlug(raw.slug ?? "");
  const content = raw.content ?? "";
  if (!validSlug(slug) || content === "") return null;
  return { slug, content };
}

/** 按 slug 去重，后写的覆盖先写的，保持首次出现的顺序。 */
export function uniqueSnippets(list: readonly Snippet[]): Snippet[] {
  const seen = new Map<string, Snippet>();
  for (const item of list) {
    const clean = cleanSnippet(item);
    if (!clean) continue;
    seen.set(clean.slug, clean);
  }
  return [...seen.values()];
}

export function snippetPreview(content: string, max = 80): string {
  const one = content.replace(/\s+/g, " ").trim();
  return one.length > max ? `${one.slice(0, max)}…` : one;
}

export function filterSnippets(snippets: readonly Snippet[], query: string): Snippet[] {
  const q = query.toLowerCase().trim();
  return snippets.filter((s) => fuzzyMatch(s.slug, query) || s.content.toLowerCase().includes(q));
}

/**
 * 光标前若是 `$` 或 `$slug`（`$` 在开头或空白之后），取出过滤词。
 * 词中间的 `$`（如 `a$b`）不当作唤起，避免误伤普通文本。
 */
export function snippetQuery(text: string, caret = text.length): SnippetHit | null {
  const at = Math.max(0, Math.min(caret, text.length));
  let i = at;
  while (i > 0 && SLUG_CHAR.test(text[i - 1]!)) i -= 1;
  if (i === 0 || text[i - 1] !== "$") return null;
  const start = i - 1;
  if (start > 0 && !/\s/.test(text[start - 1]!)) return null;
  return { start, query: text.slice(i, at) };
}

/** 把 `[start, caret)` 换成常用语正文，光标落到展开文本末尾。 */
export function expandSnippet(text: string, start: number, caret: number, content: string): { text: string; caret: number } {
  const from = Math.max(0, Math.min(start, text.length));
  const to = Math.max(from, Math.min(caret, text.length));
  return { text: text.slice(0, from) + content + text.slice(to), caret: from + content.length };
}

/** 在光标处插入常用语正文。 */
export function insertSnippet(text: string, caret: number, content: string): { text: string; caret: number } {
  const at = Math.max(0, Math.min(caret, text.length));
  return expandSnippet(text, at, at, content);
}

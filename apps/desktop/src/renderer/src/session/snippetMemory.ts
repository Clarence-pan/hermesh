/** 本机常用语，与 session-composer 同一层 localStorage。 */
export const SNIPPETS_KEY = "prompt-snippets";
export const SNIPPETS_EVENT = "hermesh-snippets";

export type Snippet = { slug: string; content: string };

const SLUG_OK = /^[\p{L}\p{N}_-]+$/u;

/** 与 @hermesh/core uniqueSnippets 相同；本文件不引用 core，方便 Node 测试直接跑。 */
function uniqueSnippets(list: readonly Snippet[]): Snippet[] {
  const seen = new Map<string, Snippet>();
  for (const item of list) {
    const slug = (item.slug ?? "").trim().replace(/^\$+/, "").trim();
    const content = item.content ?? "";
    if (!SLUG_OK.test(slug) || content === "") continue;
    seen.set(slug, { slug, content });
  }
  return [...seen.values()];
}

export interface SnippetStore {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}

const defaultStore = (): SnippetStore | undefined => (typeof localStorage === "undefined" ? undefined : localStorage);

export function readSnippets(store: SnippetStore | undefined = defaultStore()): Snippet[] {
  if (!store) return [];
  try {
    const raw = store.getItem(SNIPPETS_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return [];
    return uniqueSnippets(parsed as Snippet[]);
  } catch {
    return [];
  }
}

export function writeSnippets(list: readonly Snippet[], store: SnippetStore | undefined = defaultStore()): Snippet[] {
  const clean = uniqueSnippets(list);
  store?.setItem(SNIPPETS_KEY, JSON.stringify(clean));
  if (typeof window !== "undefined") window.dispatchEvent(new Event(SNIPPETS_EVENT));
  return clean;
}

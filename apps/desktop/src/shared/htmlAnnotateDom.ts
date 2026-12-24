/** 在真实 DOM 上生成稳定选择器、XPath 与 DOM 路径。探针脚本与单测共用同一套规则。 */

export type DomEl = {
  nodeType: number;
  tagName: string;
  id: string;
  parentElement: DomEl | null;
  children: DomEl[];
  getAttribute(name: string): string | null;
  hasAttribute(name: string): boolean;
};

const UNIQUE_ATTRS = ["data-testid", "data-test", "data-id", "name", "aria-label"];

export function cssEscape(value: string): string {
  return value.replace(/[^a-zA-Z0-9_-]/g, (ch) => `\\${ch}`);
}

function attrEscape(value: string): string {
  return value.replace(/\\/g, "\\\\").replace(/"/g, '\\"');
}

function tagOf(el: DomEl): string {
  return el.tagName.toLowerCase();
}

function siblingsOfType(el: DomEl): DomEl[] {
  const parent = el.parentElement;
  if (!parent) return [el];
  const tag = tagOf(el);
  return [...parent.children].filter((c) => c.nodeType === 1 && tagOf(c) === tag);
}

function nthOfType(el: DomEl): number {
  return siblingsOfType(el).indexOf(el) + 1;
}

function uniqueAttr(el: DomEl, root: { querySelectorAll(sel: string): ArrayLike<unknown> }): string | null {
  for (const name of UNIQUE_ATTRS) {
    const v = el.getAttribute(name);
    if (!v) continue;
    const sel = `[${name}="${attrEscape(v)}"]`;
    try {
      if (root.querySelectorAll(sel).length === 1) return sel;
    } catch {
      /* 非法属性值则跳过 */
    }
  }
  return null;
}

/** 优先 #id、data-testid 等唯一属性，否则带 :nth-of-type 的结构路径。 */
export function cssSelector(el: DomEl, root: { querySelectorAll(sel: string): ArrayLike<unknown>; getElementById?(id: string): unknown }): string {
  if (el.id) {
    const byId = root.getElementById?.(el.id);
    if (byId === el || (!byId && root.querySelectorAll(`#${cssEscape(el.id)}`).length === 1)) return `#${cssEscape(el.id)}`;
  }
  const uniq = uniqueAttr(el, root);
  if (uniq) return uniq;
  const parts: string[] = [];
  let cur: DomEl | null = el;
  while (cur && cur.nodeType === 1 && tagOf(cur) !== "html") {
    let part = tagOf(cur);
    if (cur.id) {
      part = `#${cssEscape(cur.id)}`;
      parts.unshift(part);
      break;
    }
    const n = nthOfType(cur);
    const same = siblingsOfType(cur).length;
    if (same > 1) part += `:nth-of-type(${n})`;
    parts.unshift(part);
    cur = cur.parentElement;
  }
  return parts.join(" > ") || tagOf(el);
}

function xpathIndex(el: DomEl): number {
  const parent = el.parentElement;
  if (!parent) return 1;
  const tag = tagOf(el);
  let i = 0;
  for (const c of parent.children) {
    if (c.nodeType === 1 && tagOf(c) === tag) {
      i++;
      if (c === el) return i;
    }
  }
  return 1;
}

/** 带同名兄弟序号的 XPath。 */
export function xpathOf(el: DomEl): string {
  const parts: string[] = [];
  let cur: DomEl | null = el;
  while (cur && cur.nodeType === 1) {
    parts.unshift(`${tagOf(cur)}[${xpathIndex(cur)}]`);
    cur = cur.parentElement;
  }
  return "/" + parts.join("/");
}

/** 可读 DOM 路径，例如 main > section.hero > button.primary。 */
export function domPathOf(el: DomEl): string {
  const parts: string[] = [];
  let cur: DomEl | null = el;
  while (cur && cur.nodeType === 1 && tagOf(cur) !== "html") {
    let part = tagOf(cur);
    if (cur.id) part += `#${cur.id}`;
    else {
      const cls = (cur.getAttribute("class") ?? "").trim().split(/\s+/).filter(Boolean).slice(0, 2);
      if (cls.length) part += "." + cls.join(".");
    }
    parts.unshift(part);
    cur = cur.parentElement;
  }
  return parts.join(" > ");
}

export function clipText(s: string, max: number): string {
  const t = s.replace(/\s+/g, " ").trim();
  return t.length <= max ? t : t.slice(0, max);
}

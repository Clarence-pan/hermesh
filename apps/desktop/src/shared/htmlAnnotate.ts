/** HTML 预览多点标注：探针世界编号、字段上限，以及主进程对页面数据的消毒。 */

export const PROBE_WORLD = 1000;
export const OUTER_HTML_MAX = 300;
export const TEXT_MAX = 80;
export const SELECTOR_MAX = 500;
export const XPATH_MAX = 500;
export const DOM_PATH_MAX = 400;
export const TAG_MAX = 40;
export const COMMENT_MAX = 2000;
export const MAX_ANNOTATIONS = 24;

export type HtmlRect = { x: number; y: number; w: number; h: number };

export type HtmlHit = {
  selector: string;
  xpath: string;
  dom_path: string;
  tag: string;
  outer_html: string;
  text: string;
  rect: HtmlRect;
  doc_rect: HtmlRect;
};

export type HtmlAnchor = HtmlHit & {
  n: number;
  comment: string;
  stale?: boolean;
  hidden?: boolean;
  kind: "element" | "region";
};

export type HtmlAnnotateMode = { on: boolean };

const finite = (n: unknown): n is number => typeof n === "number" && Number.isFinite(n);

export function clip(s: unknown, max: number): string {
  if (typeof s !== "string") return "";
  return s.length <= max ? s : s.slice(0, max);
}

export function rectOf(v: unknown): HtmlRect | null {
  if (!v || typeof v !== "object") return null;
  const r = v as Record<string, unknown>;
  if (![r.x, r.y, r.w, r.h].every(finite)) return null;
  const w = Math.max(0, r.w as number);
  const h = Math.max(0, r.h as number);
  return { x: r.x as number, y: r.y as number, w, h };
}

/** 页面脚本不可信：只收类型正确、长度截断后的命中数据。 */
export function sanitizeHit(v: unknown): HtmlHit | null {
  if (!v || typeof v !== "object") return null;
  const o = v as Record<string, unknown>;
  const rect = rectOf(o.rect);
  const doc = rectOf(o.doc_rect);
  if (!rect || !doc) return null;
  const tag = clip(o.tag, TAG_MAX).toLowerCase().replace(/[^a-z0-9:-]/g, "");
  if (!tag) return null;
  return {
    selector: clip(o.selector, SELECTOR_MAX),
    xpath: clip(o.xpath, XPATH_MAX),
    dom_path: clip(o.dom_path, DOM_PATH_MAX),
    tag,
    outer_html: clip(o.outer_html, OUTER_HTML_MAX),
    text: clip(o.text, TEXT_MAX),
    rect,
    doc_rect: doc,
  };
}

export function sanitizeAnchor(v: unknown): HtmlAnchor | null {
  const hit = sanitizeHit(v);
  if (!hit || !v || typeof v !== "object") return null;
  const o = v as Record<string, unknown>;
  const n = o.n;
  if (typeof n !== "number" || !Number.isSafeInteger(n) || n < 1 || n > MAX_ANNOTATIONS) return null;
  const kind = o.kind === "region" ? "region" : "element";
  return {
    ...hit,
    n,
    kind,
    comment: clip(o.comment, COMMENT_MAX),
    stale: o.stale === true,
    hidden: o.hidden === true,
  };
}

export function pngSize(data: Uint8Array): { w: number; h: number } | null {
  if (data.length < 24) return null;
  if (data[0] !== 0x89 || data[1] !== 0x50 || data[2] !== 0x4e || data[3] !== 0x47) return null;
  const w = (data[16]! << 24) | (data[17]! << 16) | (data[18]! << 8) | data[19]!;
  const h = (data[20]! << 24) | (data[21]! << 16) | (data[22]! << 8) | data[23]!;
  if (w <= 0 || h <= 0) return null;
  return { w, h };
}

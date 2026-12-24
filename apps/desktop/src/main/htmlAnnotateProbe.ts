import { OUTER_HTML_MAX, PROBE_WORLD, TEXT_MAX } from "../shared/htmlAnnotate";

export { PROBE_WORLD };

/** 注入预览隔离世界的只读探针：不改页面 DOM，只做命中测试与几何回报。 */
export const probeSource = `(() => {
  if (window.__hermeshProbe) return true;
  const OUTER = ${OUTER_HTML_MAX};
  const TEXT = ${TEXT_MAX};
  const UNIQUE = ["data-testid", "data-test", "data-id", "name", "aria-label"];
  const host = window.hermeshAnnotateHost;
  let on = false;
  let watching = [];
  let raf = 0;

  const clip = (s, n) => {
    s = String(s ?? "");
    return s.length <= n ? s : s.slice(0, n);
  };
  const cssEscape = (v) => String(v).replace(/[^a-zA-Z0-9_-]/g, (ch) => "\\\\" + ch);
  const attrEscape = (v) => String(v).replace(/\\\\/g, "\\\\\\\\").replace(/"/g, '\\\\"');
  const tagOf = (el) => el.tagName.toLowerCase();
  const siblingsOfType = (el) => {
    const p = el.parentElement;
    if (!p) return [el];
    const tag = tagOf(el);
    return [...p.children].filter((c) => c.nodeType === 1 && tagOf(c) === tag);
  };
  const cssSelector = (el) => {
    if (el.id) {
      try { if (document.querySelectorAll("#" + cssEscape(el.id)).length === 1) return "#" + cssEscape(el.id); } catch (e) {}
    }
    for (const name of UNIQUE) {
      const v = el.getAttribute(name);
      if (!v) continue;
      const sel = "[" + name + "=\\"" + attrEscape(v) + "\\"]";
      try { if (document.querySelectorAll(sel).length === 1) return sel; } catch (e) {}
    }
    const parts = [];
    let cur = el;
    while (cur && cur.nodeType === 1 && tagOf(cur) !== "html") {
      let part = tagOf(cur);
      if (cur.id) { parts.unshift("#" + cssEscape(cur.id)); break; }
      const same = siblingsOfType(cur);
      if (same.length > 1) part += ":nth-of-type(" + (same.indexOf(cur) + 1) + ")";
      parts.unshift(part);
      cur = cur.parentElement;
    }
    return parts.join(" > ") || tagOf(el);
  };
  const xpathIndex = (el) => {
    const p = el.parentElement;
    if (!p) return 1;
    const tag = tagOf(el);
    let i = 0;
    for (const c of p.children) {
      if (c.nodeType === 1 && tagOf(c) === tag) { i++; if (c === el) return i; }
    }
    return 1;
  };
  const xpathOf = (el) => {
    const parts = [];
    let cur = el;
    while (cur && cur.nodeType === 1) { parts.unshift(tagOf(cur) + "[" + xpathIndex(cur) + "]"); cur = cur.parentElement; }
    return "/" + parts.join("/");
  };
  const domPathOf = (el) => {
    const parts = [];
    let cur = el;
    while (cur && cur.nodeType === 1 && tagOf(cur) !== "html") {
      let part = tagOf(cur);
      if (cur.id) part += "#" + cur.id;
      else {
        const cls = (cur.getAttribute("class") || "").trim().split(/\\s+/).filter(Boolean).slice(0, 2);
        if (cls.length) part += "." + cls.join(".");
      }
      parts.unshift(part);
      cur = cur.parentElement;
    }
    return parts.join(" > ");
  };
  const rectOf = (r) => ({ x: r.left, y: r.top, w: r.width, h: r.height });
  const docRectOf = (el) => {
    const r = el.getBoundingClientRect();
    return { x: r.left + window.scrollX, y: r.top + window.scrollY, w: r.width, h: r.height };
  };
  const meta = (el) => {
    const r = el.getBoundingClientRect();
    const html = el.outerHTML || "";
    const text = (el.innerText || el.textContent || "").replace(/\\s+/g, " ").trim();
    return {
      selector: cssSelector(el),
      xpath: xpathOf(el),
      dom_path: domPathOf(el),
      tag: tagOf(el),
      outer_html: clip(html, OUTER),
      text: clip(text, TEXT),
      rect: rectOf(r),
      doc_rect: docRectOf(el),
    };
  };
  const visible = (rect) => rect.w > 0 && rect.h > 0 && rect.x + rect.w > 0 && rect.y + rect.h > 0 && rect.x < innerWidth && rect.y < innerHeight;
  const find = (sel, xp) => {
    if (sel) { try { const el = document.querySelector(sel); if (el) return el; } catch (e) {} }
    if (xp) {
      try {
        const n = document.evaluate(xp, document, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue;
        if (n && n.nodeType === 1) return n;
      } catch (e) {}
    }
    return null;
  };
  const reportWatch = () => {
    if (!host || !watching.length) return;
    const items = watching.map((w) => {
      if (w.kind === "region") {
        const rect = { x: w.doc_rect.x - window.scrollX, y: w.doc_rect.y - window.scrollY, w: w.doc_rect.w, h: w.doc_rect.h };
        return { n: w.n, rect, stale: false, hidden: !visible(rect) };
      }
      const el = find(w.selector, w.xpath);
      if (!el) return { n: w.n, rect: w.rect, stale: true, hidden: true };
      const rect = rectOf(el.getBoundingClientRect());
      return { n: w.n, rect, doc_rect: docRectOf(el), stale: false, hidden: !visible(rect) };
    });
    host.report({ kind: "rects", items });
  };
  const schedule = () => {
    if (raf) return;
    raf = requestAnimationFrame(() => { raf = 0; reportWatch(); });
  };
  const block = (e) => {
    if (!on) return;
    e.preventDefault();
    e.stopPropagation();
    e.stopImmediatePropagation();
  };
  for (const type of ["click", "auxclick", "dblclick", "mousedown", "mouseup", "pointerdown", "pointerup", "submit", "contextmenu"]) {
    document.addEventListener(type, block, true);
  }
  document.addEventListener("scroll", schedule, true);
  window.addEventListener("resize", schedule);
  window.addEventListener("scroll", schedule, true);

  const hit = (x, y) => {
    const el = document.elementFromPoint(x, y);
    if (!el || el === document.documentElement || el === document.body) {
      const body = document.body || document.documentElement;
      return body ? meta(body) : null;
    }
    return meta(el);
  };
  const region = (x, y, w, h) => {
    const cx = x + w / 2, cy = y + h / 2;
    const el = document.elementFromPoint(cx, cy) || document.body;
    const m = el ? meta(el) : { selector: "", xpath: "", dom_path: "", tag: "region", outer_html: "", text: "", rect: { x, y, w, h }, doc_rect: { x: x + scrollX, y: y + scrollY, w, h } };
    m.rect = { x, y, w, h };
    m.doc_rect = { x: x + window.scrollX, y: y + window.scrollY, w, h };
    m.tag = m.tag || "region";
    return m;
  };

  window.__hermeshProbe = {
    setMode(v) { on = !!v; if (!on) watching = []; },
    hit,
    region,
    watch(list) { watching = Array.isArray(list) ? list : []; reportWatch(); },
    snapshot() { return { childCount: document.documentElement ? document.documentElement.childElementCount : 0, html: document.documentElement ? document.documentElement.outerHTML.length : 0 }; },
  };
  return true;
})()`;

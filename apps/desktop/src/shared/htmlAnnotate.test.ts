import assert from "node:assert/strict";
import { test } from "node:test";
import { clip, pngSize, sanitizeHit, OUTER_HTML_MAX, TEXT_MAX } from "./htmlAnnotate.ts";
import { cssSelector, xpathOf, domPathOf, type DomEl } from "./htmlAnnotateDom.ts";

function el(tag: string, attrs: Record<string, string> = {}, children: DomEl[] = [], id = ""): DomEl {
  const node: DomEl = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    id,
    parentElement: null,
    children,
    getAttribute: (name) => (name === "id" ? id || null : (attrs[name] ?? null)),
    hasAttribute: (name) => name === "id" ? !!id : name in attrs,
  };
  for (const c of children) c.parentElement = node;
  return node;
}

function rootOf(tree: DomEl) {
  const all: DomEl[] = [];
  const walk = (n: DomEl) => {
    all.push(n);
    for (const c of n.children) walk(c);
  };
  walk(tree);
  return {
    getElementById: (id: string) => all.find((n) => n.id === id) ?? null,
    querySelectorAll: (sel: string) => {
      if (sel.startsWith("#")) return all.filter((n) => n.id === sel.slice(1));
      const m = /^\[([^=]+)="(.*)"\]$/.exec(sel);
      if (m) return all.filter((n) => n.getAttribute(m[1]!) === m[2]);
      return [];
    },
  };
}

test("css selector prefers id, then unique attributes, then nth-of-type path", () => {
  const btn = el("button", { class: "primary" }, [], "go");
  const other = el("button", { class: "primary" });
  const section = el("section", { class: "hero" }, [btn, other]);
  const main = el("main", {}, [section]);
  const html = el("html", {}, [el("body", {}, [main])]);
  const root = rootOf(html);
  assert.equal(cssSelector(btn, root), "#go");
  const a = el("button", { "data-testid": "save" });
  const b = el("button", { "data-testid": "cancel" });
  const wrap = el("div", {}, [a, b]);
  const tree = el("html", {}, [wrap]);
  assert.equal(cssSelector(a, rootOf(tree)), '[data-testid="save"]');
  assert.match(cssSelector(other, root), /button:nth-of-type\(2\)/);
});

test("xpath uses sibling indices and dom path keeps tag class", () => {
  const one = el("p", {}, [], "");
  const two = el("p", { class: "lead" });
  const body = el("body", {}, [one, two]);
  el("html", {}, [body]);
  assert.equal(xpathOf(two), "/html[1]/body[1]/p[2]");
  assert.equal(domPathOf(two), "body > p.lead");
});

test("sanitizeHit clamps untrusted page strings and rejects bad rects", () => {
  const hit = sanitizeHit({
    selector: "x".repeat(800),
    xpath: "/html",
    dom_path: "body",
    tag: "BUTTON",
    outer_html: "h".repeat(OUTER_HTML_MAX + 40),
    text: "t".repeat(TEXT_MAX + 10),
    rect: { x: 1, y: 2, w: 3, h: 4 },
    doc_rect: { x: 1, y: 2, w: 3, h: 4 },
  });
  assert.ok(hit);
  assert.equal(hit!.tag, "button");
  assert.equal(hit!.outer_html.length, OUTER_HTML_MAX);
  assert.equal(hit!.text.length, TEXT_MAX);
  assert.equal(sanitizeHit({ tag: "div" }), null);
  assert.equal(clip(12, 4), "");
});

test("pngSize reads IHDR", () => {
  const png = Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 10, 0, 0, 0, 20]);
  assert.deepEqual(pngSize(png), { w: 10, h: 20 });
  assert.equal(pngSize(new Uint8Array([1, 2, 3])), null);
});

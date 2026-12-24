import assert from "node:assert/strict";
import { test } from "node:test";
import { splitHtmlAnnotations, withHtmlAnnotations, type HtmlAnnotPart } from "./htmlAnnotations.ts";

const part: HtmlAnnotPart = {
  file: "docs/demo.html",
  run: "run1",
  n: 1,
  kind: "element",
  comment: "把标题改短",
  selector: "#hero",
  xpath: "/html[1]/body[1]/h1[1]",
  dom_path: "body > h1#hero",
  tag: "h1",
  outer_html: "<h1 id=\"hero\">Hello</h1>",
  text: "Hello",
  rect: { x: 10, y: 20, w: 100, h: 30 },
  doc_rect: { x: 10, y: 20, w: 100, h: 30 },
};

test("HTML annotations record round-trips and hides JSON from the transcript", () => {
  const message = withHtmlAnnotations("please apply", [part, { ...part, n: 2, comment: "按钮加大" }], { w: 800, h: 600, dpr: 2 }, 1);
  const split = splitHtmlAnnotations(message);
  assert.equal(split.text, "please apply");
  assert.equal(split.record?.file, "docs/demo.html");
  assert.equal(split.record?.overview_image, 2);
  assert.deepEqual(split.record?.annotations.map((a) => a.image), [3, 4]);
  assert.equal(split.record?.annotations[0]?.comment, "把标题改短");
  assert.equal(withHtmlAnnotations("text", [], { w: 1, h: 1, dpr: 1 }), "text");
});

test("malformed HTML annotation records stay visible", () => {
  const cut = withHtmlAnnotations("text", [part], { w: 8, h: 8, dpr: 1 }).slice(0, -4);
  assert.equal(splitHtmlAnnotations(cut).text, cut);
  const invalid = withHtmlAnnotations("text", [part], { w: 8, h: 8, dpr: 1 }).replace('"n":1', '"n":null');
  assert.equal(splitHtmlAnnotations(invalid).text, invalid);
});

test("composer send payload keeps supplementary text and numbered annotations", () => {
  const extra = "按标注改这一页";
  const message = withHtmlAnnotations(extra, [part], { w: 640, h: 480, dpr: 1 }, 0);
  assert.match(message, /^按标注改这一页/);
  assert.match(message, /\[HTML annotations v1\]/);
  const rec = splitHtmlAnnotations(message).record!;
  assert.equal(rec.annotations[0]?.selector, "#hero");
  assert.equal(rec.annotations[0]?.comment, "把标题改短");
  assert.equal(rec.overview_image, 1);
  assert.equal(rec.annotations[0]?.image, 2);
});

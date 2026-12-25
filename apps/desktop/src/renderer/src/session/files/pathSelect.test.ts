import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";

const here = import.meta.dirname;
const filesCss = fs.readFileSync(path.join(here, "files.css"), "utf8");
const appCss = fs.readFileSync(path.join(here, "../../styles/app.css"), "utf8");
const previewCss = fs.readFileSync(path.join(here, "../../her/preview/preview.css"), "utf8");
const sidePanel = fs.readFileSync(path.join(here, "SidePanel.tsx"), "utf8");
const changesView = fs.readFileSync(path.join(here, "ChangesView.tsx"), "utf8");
const filePreview = fs.readFileSync(path.join(here, "../../her/preview/FilePreview.tsx"), "utf8");
const deliveries = fs.readFileSync(path.join(here, "../../her/Deliveries.tsx"), "utf8");

/** 取出选择器对应的第一条规则体（files.css / preview.css 把规则写在一行）。 */
function ruleBody(css: string, selector: string): string {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = css.match(new RegExp(`${escaped}\\{([^}]+)\\}`));
  assert.ok(m, `missing CSS rule ${selector}`);
  return m[1]!;
}

function assertSelectable(body: string, label: string, drag = true) {
  assert.match(body, /user-select:\s*text/, `${label} must allow text selection`);
  assert.match(body, /-webkit-user-select:\s*text/, `${label} must allow webkit text selection`);
  assert.match(body, /cursor:\s*text/, `${label} must show the text cursor`);
  if (drag) assert.match(body, /-webkit-app-region:\s*no-drag/, `${label} must not drag the window`);
  assert.doesNotMatch(body, /user-select:\s*none/, `${label} must not block selection`);
}

test("app chrome still defaults to unselectable text", () => {
  assert.match(appCss, /body\{[^}]*user-select:\s*none/);
});

test("side panel path and address bar text can be selected and copied", () => {
  assertSelectable(ruleBody(filesCss, ".sfp-path,.sfp-addr"), ".sfp-path,.sfp-addr");
  // 目录和文件名在同一段连续文本里，拖选可以跨过中间的斜杠。
  assertSelectable(ruleBody(filesCss, ".sfp-path *,.sfp-addr *"), ".sfp-path *,.sfp-addr *", false);
});

test("Her file preview header name can be selected and copied", () => {
  assertSelectable(ruleBody(previewCss, ".fpv-name"), ".fpv-name");
  assertSelectable(ruleBody(previewCss, ".fpv-name *"), ".fpv-name *", false);
});

test("path spans stay plain text next to the more menu, with directory and filename in one run", () => {
  // 编码会话：文件栏、页面地址栏、改动栏都把路径画成 span，没有点击处理。
  assert.match(sidePanel, /<span className="sfp-path" title=\{path\}>\{where\}<\/span>/);
  assert.match(sidePanel, /<span className="sfp-addr" title=\{path\}>\{where\}<\/span>/);
  assert.match(sidePanel, /<span dir="ltr">\s*\{path\.slice\(0, path\.lastIndexOf\("\/"\) \+ 1\)\}\s*<b>\{tab\.name\}<\/b>/);
  assert.match(sidePanel, /fileMenu\(/);
  assert.doesNotMatch(sidePanel, /sfp-path[^>]*onClick/);
  assert.doesNotMatch(sidePanel, /sfp-addr[^>]*onClick/);

  assert.match(changesView, /<span className="sfp-path" title=\{path\}>/);
  assert.match(changesView, /<span dir="ltr">\s*\{path\.slice\(0, path\.lastIndexOf\("\/"\) \+ 1\)\}\s*<b>\{name\}<\/b>/);
  assert.match(changesView, /fileMenu\(/);
  assert.doesNotMatch(changesView, /sfp-path[^>]*onClick/);

  assert.match(filePreview, /<span className="fpv-name" title=\{name\}>/);
  assert.match(deliveries, /<span className="fpv-name" title=\{file\.name\}>/);
});

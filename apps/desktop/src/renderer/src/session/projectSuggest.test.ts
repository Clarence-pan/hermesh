import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
test("plus menu and @ suggest are wired in Her and coding-agent composers", () => {
  const root = path.join(import.meta.dirname, "..");
  const session = fs.readFileSync(path.join(root, "session/Composer.tsx"), "utf8");
  const her = fs.readFileSync(path.join(root, "her/Composer.tsx"), "utf8");
  for (const src of [session, her]) {
    assert.match(src, /projectQuery/);
    assert.match(src, /ProjectSuggest/);
    assert.match(src, /ProjectPicker/);
    assert.match(src, /composer\.citeProject/);
  }
  assert.match(session, /composer-cite-project/);
  assert.match(her, /her-composer-cite-project/);
});

test("@ suggest is a floating popover in both composers", () => {
  const root = path.join(import.meta.dirname, "..");
  const src = fs.readFileSync(path.join(root, "session/ProjectSuggest.tsx"), "utf8");
  assert.match(src, /SuggestPopover/);
  assert.match(src, /project-suggest/);
  const session = fs.readFileSync(path.join(root, "session/Composer.tsx"), "utf8");
  const her = fs.readFileSync(path.join(root, "her/Composer.tsx"), "utf8");
  assert.match(session, /onClose=\{\(\) => setProjectClosed\(true\)\}/);
  assert.match(her, /onClose=\{\(\) => setProjectClosed\(true\)\}/);
});

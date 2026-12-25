import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { skillSuggestKeys } from "./skillSuggestKeys.ts";

function key(name: string, extra: Partial<{ shiftKey: boolean; metaKey: boolean; ctrlKey: boolean; altKey: boolean }> = {}) {
  let prevented = false;
  return {
    event: {
      key: name,
      shiftKey: extra.shiftKey ?? false,
      metaKey: extra.metaKey ?? false,
      ctrlKey: extra.ctrlKey ?? false,
      altKey: extra.altKey ?? false,
      preventDefault: () => {
        prevented = true;
      },
    },
    prevented: () => prevented,
  };
}

test("dollar suggest moves with arrows, picks with Enter or Tab, and Esc leaves the typed text", () => {
  let active = 0;
  let picked = 0;
  let closed = 0;
  const down = key("ArrowDown");
  assert.equal(skillSuggestKeys(down.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(active, 1);
  const tab = key("Tab");
  assert.equal(skillSuggestKeys(tab.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(picked, 1);
  const enter = key("Enter");
  assert.equal(skillSuggestKeys(enter.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(picked, 2);
  const esc = key("Escape");
  assert.equal(skillSuggestKeys(esc.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(closed, 1);
});

test("dollar suggest stays closed so Codex $skill can still be typed", () => {
  const enter = key("Enter");
  assert.equal(skillSuggestKeys(enter.event, false, 3, 0, () => {}, () => {}, () => {}), false);
  assert.equal(enter.prevented(), false);
});

test("plus menu and dollar suggest are wired in Her and coding-agent composers", () => {
  const root = path.join(import.meta.dirname, "..");
  const session = fs.readFileSync(path.join(root, "session/Composer.tsx"), "utf8");
  const her = fs.readFileSync(path.join(root, "her/Composer.tsx"), "utf8");
  for (const src of [session, her]) {
    assert.match(src, /insertSnippet/);
    assert.match(src, /snippetQuery/);
    assert.match(src, /SnippetPicker/);
    assert.match(src, /SnippetSuggest/);
    assert.match(src, /composer\.insertSnippet/);
  }
  assert.match(session, /composer-insert-snippet/);
  assert.match(her, /her-composer-insert-snippet/);
});

test("dollar suggest uses the same floating popover as slash and @", () => {
  const root = path.join(import.meta.dirname, "..");
  const src = fs.readFileSync(path.join(root, "session/SnippetSuggest.tsx"), "utf8");
  assert.match(src, /SuggestPopover/);
});

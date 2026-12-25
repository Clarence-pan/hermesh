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

test("slash suggest moves with arrows and picks with Enter", () => {
  let active = 0;
  let picked = 0;
  let closed = 0;
  const down = key("ArrowDown");
  assert.equal(skillSuggestKeys(down.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(active, 1);
  const enter = key("Enter");
  assert.equal(skillSuggestKeys(enter.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(picked, 1);
  const esc = key("Escape");
  assert.equal(skillSuggestKeys(esc.event, true, 3, active, (i) => (active = i), () => picked++, () => closed++), true);
  assert.equal(closed, 1);
});

test("slash suggest leaves typing alone when the list is closed", () => {
  const enter = key("Enter");
  assert.equal(skillSuggestKeys(enter.event, false, 3, 0, () => {}, () => {}, () => {}), false);
  assert.equal(enter.prevented(), false);
});

test("slash, project, and snippet suggests float above the composer as popovers", () => {
  const root = path.join(import.meta.dirname, "..");
  const pop = fs.readFileSync(path.join(root, "session/SuggestPopover.tsx"), "utf8");
  assert.match(pop, /createPortal/);
  assert.match(pop, /document\.body/);
  for (const name of ["SkillSuggest.tsx", "ProjectSuggest.tsx", "SnippetSuggest.tsx"]) {
    const src = fs.readFileSync(path.join(root, "session", name), "utf8");
    assert.match(src, /SuggestPopover/);
    assert.doesNotMatch(src, /th-slash th-skill-suggest/);
  }
  const session = fs.readFileSync(path.join(root, "session/Composer.tsx"), "utf8");
  const her = fs.readFileSync(path.join(root, "her/Composer.tsx"), "utf8");
  const page = fs.readFileSync(path.join(root, "SessionPage.tsx"), "utf8");
  assert.match(session, /<SkillSuggest/);
  assert.match(her, /<SkillSuggest/);
  assert.doesNotMatch(page, /slashRow/);
  for (const css of ["session/composer.css", "her/her.css"]) {
    const src = fs.readFileSync(path.join(root, css), "utf8");
    assert.match(src, /\.th-skill-suggest\{position:fixed/);
    assert.match(src, /\.th-skill-picker\{/);
  }
});

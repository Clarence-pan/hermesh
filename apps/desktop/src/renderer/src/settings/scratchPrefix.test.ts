import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultScratchPrefix, displayScratchPrefix, scratchPrefixToSave } from "./scratchPrefix.ts";

test("empty prefix shows and saves as the default restore", () => {
  assert.equal(displayScratchPrefix(""), defaultScratchPrefix);
  assert.equal(displayScratchPrefix("   "), defaultScratchPrefix);
  assert.equal(scratchPrefixToSave("  "), "");
});

test("custom prefix is kept after trim", () => {
  assert.equal(displayScratchPrefix(" $HOME/work "), "$HOME/work");
  assert.equal(scratchPrefixToSave("  ~/.her/workspace/  "), "~/.her/workspace/");
});

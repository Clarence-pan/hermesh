import assert from "node:assert/strict";
import { test } from "node:test";
import { isSidebarLegacyChord, isSidebarToggleChord, keys, macSidebarLegacyAccelerator, platformKeys, sidebarKeyAction } from "./keys.ts";

test("shortcuts read as each system shows them", () => {
  assert.equal(keys("Shift+CmdOrCtrl+N", "mac"), "⇧⌘N");
  assert.equal(keys("Shift+CmdOrCtrl+N", "win"), "Ctrl+Shift+N");
  assert.equal(keys("CmdOrCtrl+,", "mac"), "⌘,");
  assert.equal(keys("CmdOrCtrl+,", "win"), "Ctrl+,");
  assert.equal(keys("Alt+CmdOrCtrl+0", "win"), "Ctrl+Alt+0");
  assert.equal(keys(platformKeys.mac.toggleSidebar, "mac"), "⌘B");
  assert.equal(keys(macSidebarLegacyAccelerator, "mac"), "⌃⌘S");
  assert.equal(keys(platformKeys.mac.toggleInspector, "mac"), "⌥⌘0");
  assert.equal(keys(platformKeys.win.toggleSidebar, "win"), "Ctrl+B");
  assert.equal(keys(platformKeys.win.toggleInspector, "win"), "Ctrl+Shift+I");
  // Linux reads as Windows does.
  assert.equal(keys("Shift+CmdOrCtrl+N", "linux"), "Ctrl+Shift+N");
  assert.equal(keys(platformKeys.linux.toggleSidebar, "linux"), "Ctrl+B");
});

test("no Windows shortcut is a Ctrl+Alt one (AltGr types characters with it)", () => {
  for (const k of Object.values(platformKeys.win)) assert.ok(!(k.includes("Ctrl") && k.includes("Alt")), k);
});

const chord = (key: string, mods: Partial<{ meta: boolean; control: boolean; alt: boolean; shift: boolean }> = {}) => ({
  key,
  meta: false,
  control: false,
  alt: false,
  shift: false,
  ...mods,
});

test("sidebar chord is Cmd+B on mac and Ctrl+B elsewhere, not the legacy chord", () => {
  assert.equal(isSidebarToggleChord("mac", chord("b", { meta: true })), true);
  assert.equal(isSidebarToggleChord("mac", chord("B", { meta: true })), true);
  assert.equal(isSidebarToggleChord("mac", chord("b", { meta: true, control: true })), false);
  assert.equal(isSidebarToggleChord("mac", chord("b", { meta: true, shift: true })), false);
  assert.equal(isSidebarToggleChord("mac", chord("s", { meta: true, control: true })), false);
  assert.equal(isSidebarToggleChord("win", chord("b", { control: true })), true);
  assert.equal(isSidebarToggleChord("linux", chord("b", { control: true })), true);
  assert.equal(isSidebarToggleChord("win", chord("b", { meta: true })), false);
  assert.equal(isSidebarLegacyChord("mac", chord("s", { meta: true, control: true })), true);
  assert.equal(isSidebarLegacyChord("win", chord("s", { meta: true, control: true })), false);
});

test("sidebar key is swallowed while composing or repeating, and the legacy chord stays on the menu", () => {
  const down = { type: "keyDown", isComposing: false, isAutoRepeat: false };
  assert.equal(sidebarKeyAction("mac", { ...chord("b", { meta: true }), ...down }), "toggle");
  assert.equal(sidebarKeyAction("mac", { ...chord("b", { meta: true }), ...down, isComposing: true }), "swallow");
  assert.equal(sidebarKeyAction("mac", { ...chord("b", { meta: true }), ...down, isAutoRepeat: true }), "swallow");
  assert.equal(sidebarKeyAction("mac", { ...chord("b", { meta: true }), type: "keyUp", isComposing: false, isAutoRepeat: false }), "ignore");
  assert.equal(sidebarKeyAction("mac", { ...chord("s", { meta: true, control: true }), ...down }), "legacy");
  assert.equal(sidebarKeyAction("mac", { ...chord("s", { meta: true, control: true }), ...down, isComposing: true }), "swallow");
  assert.equal(sidebarKeyAction("linux", { ...chord("b", { control: true }), ...down }), "toggle");
  assert.equal(sidebarKeyAction("win", { ...chord("b", { control: true }), ...down, isComposing: true }), "swallow");
});

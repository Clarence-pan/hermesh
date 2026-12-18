// Shortcuts are Electron accelerators everywhere (main/menu.ts registers
// them); what the menus and the page show is made from those, in each
// system's own way (docs/windows.md §5.2).

export type KeyPlatform = "mac" | "win" | "linux";

/**
 * The shortcuts whose keys differ: Windows has no ⌃⌘, and its Ctrl+Alt is
 * AltGr on many keyboards (AltGr+0 types } or @), so they get their own.
 * macOS 边栏用 ⌘B。旧的 ⌃⌘S 仍由隐藏菜单项注册（macSidebarLegacyAccelerator）。
 */
export const platformKeys: Record<KeyPlatform, { toggleSidebar: string; toggleInspector: string }> = {
  mac: { toggleSidebar: "Cmd+B", toggleInspector: "Alt+Cmd+0" },
  win: { toggleSidebar: "Ctrl+B", toggleInspector: "Ctrl+Shift+I" },
  // Linux's keyboards are Windows' keyboards.
  linux: { toggleSidebar: "Ctrl+B", toggleInspector: "Ctrl+Shift+I" },
};

/** macOS 边栏的旧快捷键。视图菜单不列出，隐藏项的加速键默认仍然生效。 */
export const macSidebarLegacyAccelerator = "Ctrl+Cmd+S";

export type ModifierChord = { key: string; meta: boolean; control: boolean; alt: boolean; shift: boolean };

/** 边栏当前的主快捷键：macOS ⌘B，Windows/Linux Ctrl+B。不含 ⌃⌘S。 */
export function isSidebarToggleChord(platform: KeyPlatform, input: ModifierChord): boolean {
  if (input.alt || input.shift || input.key.toLowerCase() !== "b") return false;
  return platform === "mac" ? input.meta && !input.control : input.control && !input.meta;
}

/** macOS 上以前的 ⌃⌘S。其它系统没有这条。 */
export function isSidebarLegacyChord(platform: KeyPlatform, input: ModifierChord): boolean {
  return platform === "mac" && input.meta && input.control && !input.alt && !input.shift && input.key.toLowerCase() === "s";
}

export type SidebarKeyAction = "ignore" | "swallow" | "toggle" | "legacy";

/**
 * 主快捷键在按键到达页面前处理：组字和按住重复只吞掉，不切换。
 * 旧的 ⌃⌘S 交给隐藏菜单项（legacy），除非正在组字。
 */
export function sidebarKeyAction(
  platform: KeyPlatform,
  input: ModifierChord & { type: string; isComposing: boolean; isAutoRepeat: boolean },
): SidebarKeyAction {
  if (input.type !== "keyDown") return "ignore";
  const primary = isSidebarToggleChord(platform, input);
  const legacy = isSidebarLegacyChord(platform, input);
  if (!primary && !legacy) return "ignore";
  // 组字期间不切换。吞掉按键，避免菜单抢键，也避免 contenteditable 把 ⌘B 当成加粗。
  if (input.isComposing) return "swallow";
  if (!primary) return "legacy";
  if (input.isAutoRepeat) return "swallow";
  return "toggle";
}

/** "Shift+CmdOrCtrl+N" → "⇧⌘N", in the order macOS shows modifiers, or "Ctrl+Shift+N" on Windows and Linux. */
export function keys(accelerator: string, platform: KeyPlatform): string {
  const parts = accelerator.split("+");
  const key = parts.pop() ?? "";
  if (platform !== "mac") {
    const names: [string[], string][] = [[["Ctrl", "CmdOrCtrl"], "Ctrl"], [["Alt"], "Alt"], [["Shift"], "Shift"]];
    return [...names.filter(([ms]) => ms.some((m) => parts.includes(m))).map(([, name]) => name), key].join("+");
  }
  const symbols: [string, string][] = [["Ctrl", "⌃"], ["Alt", "⌥"], ["Shift", "⇧"], ["Cmd", "⌘"], ["CmdOrCtrl", "⌘"]];
  return symbols.filter(([m]) => parts.includes(m)).map(([, sym]) => sym).join("") + key;
}

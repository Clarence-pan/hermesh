import { useSyncExternalStore } from "react";

// 只读旁路面板：按主会话记住多个 Tab。旁路会话本身仍是 ForkSession，
// 但不进左侧任务列表，关掉 Tab 时从这份记录里拿掉。

export type SidecarKind = "review" | "progress";

export type SidecarTab = {
  key: string;
  sessionId: string;
  kind: SidecarKind;
  title: string;
  /** 尚未随首条消息发出的只读说明；空表示已经发过或本 Tab 一创建就发过。 */
  pendingPrompt: string;
  /** 首条消息要带的计划模式；QwenPaw 不传。 */
  plan: boolean;
};

export type SidecarPanel = {
  parentId: string;
  open: boolean;
  tabs: SidecarTab[];
  active: string | null;
  rev: number;
};

type StoredTab = Omit<SidecarTab, never>;
type StoredPanel = { parentId: string; open: boolean; tabs: StoredTab[]; active: string | null };

const storageKey = "hermesh.sidecars";
const panels = new Map<string, SidecarPanel>();
const listeners = new Set<() => void>();
let seq = 0;
let loaded = false;
let idsRev = 0;
let idsCache = new Set<string>();
let idsCacheRev = -1;

function changed(p: SidecarPanel) {
  p.rev++;
  idsRev++;
  persist();
  for (const l of listeners) l();
}

function persist() {
  try {
    const dump: StoredPanel[] = [...panels.values()].map((p) => ({
      parentId: p.parentId,
      open: p.open,
      tabs: p.tabs,
      active: p.active,
    }));
    localStorage.setItem(storageKey, JSON.stringify(dump));
  } catch {
    // 隐私模式或配额满时只留内存态。
  }
}

function load() {
  if (loaded) return;
  loaded = true;
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return;
    const dump = JSON.parse(raw) as StoredPanel[];
    if (!Array.isArray(dump)) return;
    for (const row of dump) {
      if (!row?.parentId || !Array.isArray(row.tabs)) continue;
      panels.set(row.parentId, {
        parentId: row.parentId,
        open: Boolean(row.open) && row.tabs.length > 0,
        tabs: row.tabs.filter((t) => t?.sessionId && t?.key),
        active: row.active,
        rev: 0,
      });
      for (const t of row.tabs) {
        const n = Number(String(t.key ?? "").replace(/^sc-/, ""));
        if (Number.isFinite(n) && n > seq) seq = n;
      }
    }
  } catch {
    // 坏数据当作没有旁路。
  }
}

export function sidecarOf(parentId: string): SidecarPanel {
  load();
  let p = panels.get(parentId);
  if (!p) {
    p = { parentId, open: false, tabs: [], active: null, rev: 0 };
    panels.set(parentId, p);
  }
  return p;
}

export function useSidecar(parentId: string): SidecarPanel {
  const p = sidecarOf(parentId);
  useSyncExternalStore(
    (l) => (listeners.add(l), () => listeners.delete(l)),
    () => p.rev,
  );
  return p;
}

export function useSidecarOpen(parentId: string): boolean {
  return useSyncExternalStore(
    (l) => (listeners.add(l), () => listeners.delete(l)),
    () => (parentId ? sidecarOf(parentId).open && sidecarOf(parentId).tabs.length > 0 : false),
  );
}

/** 左侧列表和搜索要藏起来的旁路会话。 */
export function sidecarSessionIds(): Set<string> {
  load();
  if (idsCacheRev === idsRev) return idsCache;
  const ids = new Set<string>();
  for (const p of panels.values()) {
    for (const t of p.tabs) ids.add(t.sessionId);
  }
  idsCache = ids;
  idsCacheRev = idsRev;
  return idsCache;
}

export function isSidecarSession(sessionId: string): boolean {
  return sidecarSessionIds().has(sessionId);
}

export function useSidecarIds(): Set<string> {
  return useSyncExternalStore(
    (l) => (listeners.add(l), () => listeners.delete(l)),
    () => sidecarSessionIds(),
  );
}

export function openSidecarTab(parentId: string, tab: Omit<SidecarTab, "key">): SidecarTab {
  const p = sidecarOf(parentId);
  const next: SidecarTab = { ...tab, key: `sc-${++seq}` };
  p.tabs = [...p.tabs, next];
  p.active = next.key;
  p.open = true;
  changed(p);
  return next;
}

export function activateSidecarTab(parentId: string, key: string) {
  const p = sidecarOf(parentId);
  if (!p.tabs.some((t) => t.key === key)) return;
  p.active = key;
  p.open = true;
  changed(p);
}

export function closeSidecarTab(parentId: string, key: string): SidecarTab | undefined {
  const p = sidecarOf(parentId);
  const i = p.tabs.findIndex((t) => t.key === key);
  if (i < 0) return undefined;
  const [gone] = p.tabs.splice(i, 1);
  p.tabs = [...p.tabs];
  if (p.active === key) p.active = p.tabs[Math.min(i, p.tabs.length - 1)]?.key ?? null;
  if (p.tabs.length === 0) {
    p.open = false;
    p.active = null;
  }
  changed(p);
  return gone;
}

export function setSidecarOpen(parentId: string, open: boolean) {
  const p = sidecarOf(parentId);
  if (p.tabs.length === 0) {
    p.open = false;
    changed(p);
    return;
  }
  p.open = open;
  changed(p);
}

export function markSidecarSent(parentId: string, sessionId: string) {
  const p = sidecarOf(parentId);
  const tab = p.tabs.find((t) => t.sessionId === sessionId);
  if (!tab || !tab.pendingPrompt) return;
  tab.pendingPrompt = "";
  changed(p);
}

/** 测试用：清空内存和存储。 */
export function resetSidecars() {
  panels.clear();
  loaded = true;
  seq = 0;
  idsRev++;
  try {
    localStorage.removeItem(storageKey);
  } catch {
    // ignore
  }
  for (const l of listeners) l();
}

/** 测试用：丢掉内存态，下次读取时从 localStorage 再加载。 */
export function reloadSidecarsForTest() {
  panels.clear();
  loaded = false;
  seq = 0;
  idsRev++;
}

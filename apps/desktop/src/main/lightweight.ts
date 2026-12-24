// 轻量模式：手动关掉主窗口渲染进程以释放内存，托盘和后台服务继续跑。
// 不自动进入，也不收缩 hermeshd / worker 池。

export type WindowBounds = { x: number; y: number; width: number; height: number };

/** 进入轻量模式前记下的主窗口位置和上次会话视图。 */
export type MainWindowSnapshot = {
  bounds?: WindowBounds;
  hash?: string;
  mainView?: string | null;
};

export type LightweightWindow = {
  isDestroyed(): boolean;
  getBounds(): WindowBounds;
  destroy(): void;
};

export type LightweightEnv = {
  mac: boolean;
  getMain(): LightweightWindow | undefined;
  snapshot(win: LightweightWindow): Promise<MainWindowSnapshot> | MainWindowSnapshot;
  cleanup(win: LightweightWindow): Promise<void> | void;
  hideDock(): void;
  showDock(): void;
  persistPreference(on: boolean): void;
  persistSnapshot(snapshot: MainWindowSnapshot): void;
  readSnapshot(): MainWindowSnapshot;
  recreate(snapshot: MainWindowSnapshot): void;
  sendToMain(channel: string, payload?: unknown): boolean;
};

export type ExitTrigger = "tray-open" | "tray-uncheck" | "notification" | "deep-link" | "second-instance" | "activate" | "settings" | "show-main";

let active = false;
let epoch = 0;
let lastSnapshot: MainWindowSnapshot = {};

export function isLightweight(): boolean {
  return active;
}

export function lastMainSnapshot(): MainWindowSnapshot {
  return lastSnapshot;
}

/** 冷启动：偏好已开则只进驻托盘，不创建主窗口。 */
export function honorPersistedLightweight(on: boolean, env: Pick<LightweightEnv, "mac" | "hideDock">): boolean {
  if (!on) {
    active = false;
    return false;
  }
  active = true;
  if (env.mac) env.hideDock();
  return true;
}

export function parseBounds(raw: unknown): WindowBounds | undefined {
  if (!raw || typeof raw !== "object") return undefined;
  const b = raw as Record<string, unknown>;
  const nums = ["x", "y", "width", "height"] as const;
  if (!nums.every((k) => typeof b[k] === "number" && Number.isFinite(b[k]))) return undefined;
  const bounds = { x: b.x as number, y: b.y as number, width: b.width as number, height: b.height as number };
  if (bounds.width < 1 || bounds.height < 1) return undefined;
  return bounds;
}

export function parseSnapshot(raw: unknown): MainWindowSnapshot {
  if (!raw || typeof raw !== "object") return {};
  const o = raw as Record<string, unknown>;
  const hash = typeof o.hash === "string" && o.hash.length < 4096 ? o.hash : undefined;
  const mainView = typeof o.mainView === "string" ? o.mainView : o.mainView === null ? null : undefined;
  return { bounds: parseBounds(o.bounds), hash, mainView };
}

/** 主窗口不该带着设置/托盘等辅助页的 hash 回来。 */
export function mainRestoreHash(hash: string | undefined): string {
  if (!hash || hash === "#") return "";
  if (hash === "#tray" || hash.startsWith("#settings") || hash.startsWith("#screen/") || hash === "#updates" || hash === "#about" || hash === "#whats-new") return "";
  return hash.startsWith("#") ? hash : "";
}

export function sendMainSafe(env: Pick<LightweightEnv, "getMain" | "sendToMain">, channel: string, payload?: unknown): boolean {
  const win = env.getMain();
  if (!win || win.isDestroyed()) return false;
  return env.sendToMain(channel, payload);
}

export async function enterLightweight(env: LightweightEnv): Promise<void> {
  const n = ++epoch;
  const win = env.getMain();
  if (win && !win.isDestroyed()) {
    try {
      lastSnapshot = parseSnapshot(await env.snapshot(win));
      if (!lastSnapshot.bounds) lastSnapshot.bounds = parseBounds(win.getBounds());
    } catch {
      lastSnapshot = { bounds: parseBounds(win.getBounds()) };
    }
    env.persistSnapshot(lastSnapshot);
    try {
      await env.cleanup(win);
    } catch {
      // 清理失败仍要销毁窗口，否则渲染进程会留下来。
    }
    if (n !== epoch) return;
    if (!win.isDestroyed()) win.destroy();
  }
  if (n !== epoch) return;
  active = true;
  env.persistPreference(true);
  if (env.mac) env.hideDock();
}

export function exitLightweight(env: LightweightEnv, trigger: ExitTrigger, recreate = true): MainWindowSnapshot {
  epoch++;
  const snap = { ...lastSnapshot, ...parseSnapshot(env.readSnapshot()) };
  lastSnapshot = snap;
  const was = active;
  active = false;
  if (was) env.persistPreference(false);
  if (env.mac) env.showDock();
  if (recreate) env.recreate(snap);
  void trigger;
  return snap;
}

/** 测试用：丢掉内存态。 */
export function resetLightweightForTest() {
  active = false;
  epoch = 0;
  lastSnapshot = {};
}

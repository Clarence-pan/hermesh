import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import {
  COLD_START_TIP_MS,
  dismissColdStartLightweightTip,
  enterLightweight,
  exitLightweight,
  honorPersistedLightweight,
  isLightweight,
  lastMainSnapshot,
  mainRestoreHash,
  offerColdStartLightweightTip,
  parseBounds,
  parseSnapshot,
  resetLightweightForTest,
  sendMainSafe,
  tipPosition,
  type ExitTrigger,
  type LightweightEnv,
  type LightweightWindow,
  type MainWindowSnapshot,
} from "./lightweight.ts";

type FakeWin = LightweightWindow & { destroyed: boolean; destroyCalls: number };

function fakeWin(bounds = { x: 40, y: 50, width: 1100, height: 720 }): FakeWin {
  const win: FakeWin = {
    destroyed: false,
    destroyCalls: 0,
    isDestroyed: () => win.destroyed,
    getBounds: () => bounds,
    destroy: () => {
      win.destroyCalls++;
      win.destroyed = true;
    },
  };
  return win;
}

function harness(opts: { mac?: boolean; win?: FakeWin | null; persisted?: boolean } = {}) {
  let win = opts.win === undefined ? fakeWin() : opts.win ?? undefined;
  let pref = opts.persisted ?? false;
  let dockHidden = false;
  let snapshot: MainWindowSnapshot = {};
  const cleanup: string[] = [];
  const sent: { channel: string; payload?: unknown }[] = [];
  const recreates: MainWindowSnapshot[] = [];
  const env: LightweightEnv = {
    mac: opts.mac ?? true,
    getMain: () => (win && !win.destroyed ? win : undefined),
    snapshot: (w) => ({
      bounds: w.getBounds(),
      hash: "",
      mainView: JSON.stringify({ selection: { kind: "session", id: "s1" } }),
    }),
    cleanup: async () => {
      cleanup.push("releaseMemory", "sessionPage", "clearCache");
    },
    hideDock: () => {
      dockHidden = true;
    },
    showDock: () => {
      dockHidden = false;
    },
    persistPreference: (on) => {
      pref = on;
    },
    persistSnapshot: (s) => {
      snapshot = s;
    },
    readSnapshot: () => snapshot,
    recreate: (s) => {
      recreates.push(s);
      win = fakeWin(s.bounds ?? { x: 0, y: 0, width: 1240, height: 800 });
    },
    sendToMain: (channel, payload) => {
      if (!win || win.destroyed) return false;
      sent.push({ channel, payload });
      return true;
    },
  };
  return {
    env,
    cleanup,
    sent,
    recreates,
    get win() {
      return win;
    },
    get pref() {
      return pref;
    },
    get dockHidden() {
      return dockHidden;
    },
    get snapshot() {
      return snapshot;
    },
  };
}

test.beforeEach(() => resetLightweightForTest());

test("entering lightweight mode destroys the main window, hides the Dock, and runs renderer cleanup", async () => {
  const h = harness();
  const win = h.win!;
  await enterLightweight(h.env);
  assert.equal(isLightweight(), true);
  assert.equal(win.destroyCalls, 1);
  assert.equal(win.destroyed, true);
  assert.equal(h.env.getMain(), undefined);
  assert.equal(h.dockHidden, true);
  assert.equal(h.pref, true);
  assert.deepEqual(h.cleanup, ["releaseMemory", "sessionPage", "clearCache"]);
  assert.deepEqual(h.snapshot.bounds, { x: 40, y: 50, width: 1100, height: 720 });
  assert.match(String(h.snapshot.mainView), /s1/);
});

test("exiting lightweight mode restores Dock, preference, bounds and last session snapshot", async () => {
  const h = harness();
  await enterLightweight(h.env);
  const snap = exitLightweight(h.env, "tray-open");
  assert.equal(isLightweight(), false);
  assert.equal(h.pref, false);
  assert.equal(h.dockHidden, false);
  assert.equal(h.recreates.length, 1);
  assert.deepEqual(snap.bounds, { x: 40, y: 50, width: 1100, height: 720 });
  assert.deepEqual(h.recreates[0].bounds, snap.bounds);
  assert.equal(h.recreates[0].mainView, snap.mainView);
  assert.ok(h.win && !h.win.destroyed);
});

test("IPC and notification sends are no-ops when the main window is gone", async () => {
  const h = harness();
  await enterLightweight(h.env);
  assert.equal(sendMainSafe(h.env, "command", "open:s1"), false);
  assert.equal(h.sent.length, 0);
  exitLightweight(h.env, "notification");
  assert.equal(sendMainSafe(h.env, "command", "open:s1"), true);
  assert.equal(h.sent[0]?.channel, "command");
});

test("every exit trigger recreates the window from the saved snapshot", async () => {
  const triggers: ExitTrigger[] = ["tray-open", "tray-uncheck", "notification", "deep-link", "second-instance", "activate", "settings"];
  for (const trigger of triggers) {
    resetLightweightForTest();
    const h = harness();
    await enterLightweight(h.env);
    exitLightweight(h.env, trigger);
    assert.equal(isLightweight(), false, trigger);
    assert.equal(h.recreates.length, 1, trigger);
    assert.deepEqual(h.recreates[0].bounds, { x: 40, y: 50, width: 1100, height: 720 }, trigger);
  }
});

test("cold start honors persisted lightweight mode without creating a window", () => {
  const h = harness({ win: null, persisted: true });
  const honored = honorPersistedLightweight(true, h.env);
  assert.equal(honored, true);
  assert.equal(isLightweight(), true);
  assert.equal(h.dockHidden, true);
  assert.equal(h.env.getMain(), undefined);
});

test("preference persistence round-trips across a simulated restart", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "hm-lw-"));
  const file = path.join(dir, "preferences.json");
  fs.writeFileSync(file, JSON.stringify({ lightweightMode: true, launchAtLogin: true }));
  const raw = JSON.parse(fs.readFileSync(file, "utf8")) as { lightweightMode?: boolean };
  assert.equal(raw.lightweightMode, true);
  resetLightweightForTest();
  const h = harness({ win: null });
  honorPersistedLightweight(raw.lightweightMode === true, h.env);
  assert.equal(isLightweight(), true);
  fs.writeFileSync(file, JSON.stringify({ ...raw, lightweightMode: false }));
  const again = JSON.parse(fs.readFileSync(file, "utf8")) as { lightweightMode?: boolean };
  assert.equal(again.lightweightMode, false);
});

test("parseBounds and restore hash reject junk and auxiliary routes", () => {
  assert.deepEqual(parseBounds({ x: 1, y: 2, width: 800, height: 600 }), { x: 1, y: 2, width: 800, height: 600 });
  assert.equal(parseBounds({ x: 1, y: 2, width: 0, height: 600 }), undefined);
  assert.equal(mainRestoreHash("#settings/general"), "");
  assert.equal(mainRestoreHash("#tray"), "");
  assert.equal(mainRestoreHash("#session"), "#session");
  assert.deepEqual(parseSnapshot({ bounds: { x: 3, y: 4, width: 900, height: 700 }, hash: "", mainView: "{}" }).bounds, {
    x: 3,
    y: 4,
    width: 900,
    height: 700,
  });
});

test("non-mac enter does not require a Dock", async () => {
  const h = harness({ mac: false });
  await enterLightweight(h.env);
  assert.equal(h.dockHidden, false);
  exitLightweight(h.env, "activate");
  assert.equal(h.recreates.length, 1);
});

test("cold start offers the tray tip and auto-dismisses it; manual enter does not", () => {
  const shown: string[] = [];
  let hidden = 0;
  let scheduled: { fn: () => void; ms: number } | undefined;
  const host = {
    show: () => shown.push("tip"),
    hide: () => {
      hidden++;
    },
    schedule: (fn: () => void, ms: number) => {
      scheduled = { fn, ms };
      return 1 as unknown as ReturnType<typeof setTimeout>;
    },
    cancel: () => {
      scheduled = undefined;
    },
  };
  const cold = harness({ win: null, persisted: true });
  honorPersistedLightweight(true, cold.env);
  assert.equal(offerColdStartLightweightTip(true, host), true);
  assert.deepEqual(shown, ["tip"]);
  assert.equal(scheduled?.ms, COLD_START_TIP_MS);
  scheduled?.fn();
  assert.equal(hidden, 1);

  resetLightweightForTest();
  shown.length = 0;
  hidden = 0;
  const manual = harness();
  return enterLightweight(manual.env).then(() => {
    assert.equal(offerColdStartLightweightTip(false, host), false);
    assert.deepEqual(shown, []);
    honorPersistedLightweight(true, cold.env);
    assert.equal(offerColdStartLightweightTip(true, host), true);
    dismissColdStartLightweightTip();
    assert.equal(hidden, 1);
    assert.equal(scheduled, undefined);
  });
});

test("tipPosition anchors to the tray icon, or the work-area corner when bounds are missing", () => {
  const area = { x: 0, y: 0, width: 1440, height: 900 };
  assert.deepEqual(tipPosition({ x: 1200, y: 0, width: 24, height: 24 }, { width: 220, height: 40 }, area), { x: 1102, y: 30 });
  assert.deepEqual(tipPosition({ x: 0, y: 0, width: 0, height: 0 }, { width: 220, height: 40 }, area), { x: 1212, y: 30 });
});

test("desktop wiring destroys the window, keeps the app alive, and exits on the required triggers", () => {
  const root = path.join(import.meta.dirname);
  const windows = fs.readFileSync(path.join(root, "windows.ts"), "utf8");
  const core = fs.readFileSync(path.join(root, "lightweight.ts"), "utf8");
  const index = fs.readFileSync(path.join(root, "index.ts"), "utf8");
  const tray = fs.readFileSync(path.join(root, "tray.ts"), "utf8");
  const ipc = fs.readFileSync(path.join(root, "ipc.ts"), "utf8");
  const signin = fs.readFileSync(path.join(root, "signin.ts"), "utf8");
  const notify = fs.readFileSync(path.join(root, "notify.ts"), "utf8");
  assert.match(core, /win\.destroy\(\)/);
  assert.match(windows, /releaseMemory/);
  assert.match(windows, /closeSessionPage/);
  assert.match(windows, /clearCache/);
  assert.match(windows, /lightweightTipWindow/);
  assert.match(windows, /dismissColdStartLightweightTip/);
  assert.match(windows, /app\.dock\?\.hide\(\)/);
  assert.match(windows, /app\.dock\?\.show\(\)/);
  assert.match(index, /window-all-closed", \(\) => \{\}/);
  assert.match(index, /applyLightweightAtStart/);
  assert.match(index, /showColdStartLightweightTip/);
  assert.match(index, /lightweightListeners\.add\(onLightweightPreference\)/);
  const environments = fs.readFileSync(path.join(root, "../renderer/src/Environments.tsx"), "utf8");
  assert.match(environments, /data-testid="overview-lightweight"/);
  assert.match(environments, /enterLightweightFromOverview/);
  assert.match(environments, /name="feather"/);
  assert.match(environments, /ov-lw/);
  assert.match(index, /showMain\("activate"\)/);
  assert.match(index, /showMain\("second-instance"\)/);
  assert.match(tray, /tray\.lightweight/);
  assert.match(tray, /showMain\("tray-open"\)/);
  assert.match(ipc, /showMain\("notification"\)/);
  assert.match(signin, /showMain\("deep-link"\)/);
  assert.match(notify, /lightweightMode/);
  assert.equal(lastMainSnapshot() !== undefined, true);
});

import assert from "node:assert/strict";
import { test } from "node:test";
import {
  activateSidecarTab,
  closeSidecarTab,
  isSidecarSession,
  markSidecarSent,
  openSidecarTab,
  reloadSidecarsForTest,
  resetSidecars,
  setSidecarOpen,
  sidecarOf,
  sidecarSessionIds,
} from "./sidecar.ts";

function installStorage() {
  const map = new Map<string, string>();
  (globalThis as { localStorage: Storage }).localStorage = {
    getItem: (k) => map.get(k) ?? null,
    setItem: (k, v) => void map.set(k, v),
    removeItem: (k) => void map.delete(k),
    clear: () => map.clear(),
    key: (i) => [...map.keys()][i] ?? null,
    get length() {
      return map.size;
    },
  };
}

test("opens a new sidecar tab without replacing existing ones", () => {
  installStorage();
  resetSidecars();
  const a = openSidecarTab("parent", { sessionId: "s1", kind: "review", title: "Review", pendingPrompt: "prompt", plan: true });
  const b = openSidecarTab("parent", { sessionId: "s2", kind: "progress", title: "Progress", pendingPrompt: "", plan: true });
  const p = sidecarOf("parent");
  assert.equal(p.tabs.length, 2);
  assert.equal(p.active, b.key);
  assert.equal(p.open, true);
  assert.equal(p.tabs[0]?.key, a.key);
  assert.deepEqual([...sidecarSessionIds()].sort(), ["s1", "s2"]);
  assert.equal(isSidecarSession("s1"), true);
  assert.equal(isSidecarSession("parent"), false);
});

test("switches and closes a single tab", () => {
  installStorage();
  resetSidecars();
  const a = openSidecarTab("parent", { sessionId: "s1", kind: "review", title: "A", pendingPrompt: "p", plan: true });
  const b = openSidecarTab("parent", { sessionId: "s2", kind: "review", title: "B", pendingPrompt: "p", plan: false });
  activateSidecarTab("parent", a.key);
  assert.equal(sidecarOf("parent").active, a.key);
  const gone = closeSidecarTab("parent", a.key);
  assert.equal(gone?.sessionId, "s1");
  assert.equal(sidecarOf("parent").tabs.length, 1);
  assert.equal(sidecarOf("parent").active, b.key);
  closeSidecarTab("parent", b.key);
  assert.equal(sidecarOf("parent").open, false);
  assert.equal(sidecarSessionIds().size, 0);
});

test("keeps a closed panel's tabs until they are dismissed", () => {
  installStorage();
  resetSidecars();
  openSidecarTab("parent", { sessionId: "s1", kind: "review", title: "A", pendingPrompt: "p", plan: true });
  setSidecarOpen("parent", false);
  assert.equal(sidecarOf("parent").open, false);
  assert.equal(sidecarOf("parent").tabs.length, 1);
  setSidecarOpen("parent", true);
  assert.equal(sidecarOf("parent").open, true);
});

test("clears the pending prompt after the first send", () => {
  installStorage();
  resetSidecars();
  openSidecarTab("parent", { sessionId: "s1", kind: "review", title: "A", pendingPrompt: "read-only", plan: true });
  markSidecarSent("parent", "s1");
  assert.equal(sidecarOf("parent").tabs[0]?.pendingPrompt, "");
});

test("does not reuse a stored tab key after reload", () => {
  installStorage();
  resetSidecars();
  const first = openSidecarTab("parent", { sessionId: "s1", kind: "review", title: "A", pendingPrompt: "p", plan: true });
  const dump = localStorage.getItem("hermesh.sidecars");
  reloadSidecarsForTest();
  localStorage.setItem("hermesh.sidecars", dump ?? "");
  // 重新从存储加载：下一次新建不能撞上已有的 sc-N。
  const second = openSidecarTab("parent", { sessionId: "s2", kind: "progress", title: "B", pendingPrompt: "", plan: true });
  assert.notEqual(second.key, first.key);
  assert.equal(sidecarOf("parent").tabs.length, 2);
});

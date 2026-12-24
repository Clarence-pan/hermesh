import assert from "node:assert/strict";
import test from "node:test";
import { enterLightweightFromOverview } from "./overview/lightweight.ts";

test("overview lightweight button asks to persist lightweightMode on", async () => {
  const calls: { lightweightMode: true }[] = [];
  await enterLightweightFromOverview((p) => {
    calls.push(p);
  });
  assert.deepEqual(calls, [{ lightweightMode: true }]);
  assert.equal(await enterLightweightFromOverview(undefined), undefined);
});

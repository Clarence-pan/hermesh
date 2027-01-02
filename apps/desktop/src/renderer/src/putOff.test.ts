import assert from "node:assert/strict";
import { test } from "node:test";
import { isPutOff, parsePutOff, problemKey, withoutSolved } from "./putOff.ts";

const day = 86_400_000;
const mac = (problems: { kind: number }[], online = true) =>
  ({ machineId: "m1", local: false, online, status: { problems } }) as unknown as Parameters<typeof withoutSolved>[1][number];
const disk = { kind: 2 };
const key = problemKey(mac([]), disk);

test("a closed reminder stays closed, but for one that comes back daily", () => {
  assert.equal(isPutOff({}, "invite:a", 0), false);
  assert.equal(isPutOff({ "invite:a": 5 }, "invite:a", 40 * day), true);
  assert.equal(isPutOff({ signer: 5 }, "signer", 5 + day - 1, true), true);
  assert.equal(isPutOff({ signer: 5 }, "signer", 5 + day, true), false);
});

test("a machine's problem is told of again once it was over, a day after it was closed at the soonest", () => {
  const off = { [key]: 0, "invite:a": 0 };
  assert.equal(withoutSolved(off, [mac([disk])], 9 * day), off, "still there");
  assert.equal(withoutSolved(off, [mac([])], day - 1), off, "come and gone within the day");
  assert.equal(withoutSolved(off, [mac([], false)], 9 * day), off, "unknown while the machine is offline");
  assert.equal(withoutSolved(off, [], 9 * day), off, "unknown before the machines are read");
  assert.deepEqual(withoutSolved(off, [mac([{ kind: 3 }])], day), { "invite:a": 0 }, "over: another problem is not this one");
});

test("only times are read back", () => {
  assert.deepEqual(parsePutOff({ a: 1, b: "2", c: null }), { a: 1 });
  assert.deepEqual(parsePutOff(undefined), {});
  assert.deepEqual(parsePutOff([1]), {});
});

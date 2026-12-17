import assert from "node:assert/strict";
import { test } from "node:test";
import { modelProvider, moveItem, nextFallbackModel, policyFrom, sharesProvider } from "./fallbacks.ts";

test("an old session with no fallbacks is a primary and the defaults", () => {
  const policy = policyFrom(undefined);
  assert.deepEqual(policy.models, []);
  assert.equal(policy.threshold, 3);
  assert.equal(policy.cooldownSecs, 3600);
  const kept = policyFrom({ models: [{ model: "anthropic/claude", thinking: "high" }], threshold: 2, cooldown_secs: 120 });
  assert.equal(kept.models[0].thinking, "high");
  assert.equal(kept.threshold, 2);
  assert.equal(kept.cooldownSecs, 120);
});

test("the provider is the part before the first slash", () => {
  assert.equal(modelProvider("openai/gpt-5"), "openai");
  assert.equal(modelProvider("local"), "local");
  assert.equal(sharesProvider("openai/a", ["anthropic/b"]), false);
  assert.equal(sharesProvider("openai/a", ["openai/b", "anthropic/c"]), true);
  assert.equal(sharesProvider("openai/a", ["", "anthropic/c"]), false);
});

test("drag order is the failover order", () => {
  assert.deepEqual(moveItem(["a", "b", "c"], 0, 2), ["b", "c", "a"]);
  assert.deepEqual(moveItem(["a", "b", "c"], 2, 0), ["c", "a", "b"]);
  assert.deepEqual(moveItem(["a"], 0, 0), ["a"]);
});

test("a new fallback prefers a provider that is not already in the list", () => {
  const catalog = [
    { id: "openai/a", provider: "openai" },
    { id: "openai/b", provider: "openai" },
    { id: "anthropic/c", provider: "anthropic" },
  ];
  assert.equal(nextFallbackModel("openai/a", [], catalog), "anthropic/c");
  assert.equal(nextFallbackModel("openai/a", ["anthropic/c"], catalog), "openai/b");
  assert.equal(nextFallbackModel("only/one", [], [{ id: "only/one", provider: "only" }]), "only/one");
  assert.equal(nextFallbackModel("x", [], []), null);
});

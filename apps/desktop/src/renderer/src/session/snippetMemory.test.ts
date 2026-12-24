import assert from "node:assert/strict";
import { test } from "node:test";
import { readSnippets, writeSnippets, type SnippetStore } from "./snippetMemory.ts";

function memory(): SnippetStore {
  const data = new Map<string, string>();
  return {
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => {
      data.set(k, v);
    },
  };
}

test("snippet store keeps multiline content and unique slugs", () => {
  const store = memory();
  writeSnippets([
    { slug: " $build ", content: "one\ntwo" },
    { slug: "build", content: "three\nfour" },
    { slug: "构建", content: "先编译" },
  ], store);
  assert.deepEqual(readSnippets(store), [
    { slug: "build", content: "three\nfour" },
    { slug: "构建", content: "先编译" },
  ]);
});

test("snippet store ignores broken json", () => {
  const store = memory();
  store.setItem("prompt-snippets", "{");
  assert.deepEqual(readSnippets(store), []);
});

test("snippet store adds, edits and deletes without dropping newlines", () => {
  const store = memory();
  writeSnippets([{ slug: "build", content: "one\ntwo" }], store);
  writeSnippets([...readSnippets(store), { slug: "review", content: "look\nagain" }], store);
  assert.deepEqual(readSnippets(store).map((s) => s.slug), ["build", "review"]);
  writeSnippets(readSnippets(store).map((s) => (s.slug === "build" ? { slug: "build", content: "three\nfour" } : s)), store);
  assert.equal(readSnippets(store)[0]?.content, "three\nfour");
  writeSnippets(readSnippets(store).filter((s) => s.slug !== "review"), store);
  assert.deepEqual(readSnippets(store), [{ slug: "build", content: "three\nfour" }]);
});

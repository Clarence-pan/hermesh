import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";

// The clients send Op as generated from schema.json. session/op has one parser, her's Op enum,
// which the Rust test round-trips. This checks the generated union did not drop a variant.

const repo = path.join(import.meta.dirname, "..", "..", "..");

function schemaOps(): string[] {
  const schema = JSON.parse(fs.readFileSync(path.join(repo, "her/crates/her-protocol/schema.json"), "utf8")) as {
    definitions: { Op: { oneOf: { properties: { type: { enum: string[] } } }[] } };
  };
  return schema.definitions.Op.oneOf.map((branch) => branch.properties.type.enum[0]).sort();
}

function generatedOps(): string[] {
  const src = fs.readFileSync(path.join(repo, "packages/her-protocol/src/generated.ts"), "utf8");
  const start = src.indexOf("export type Op = {");
  const end = src.indexOf("\nexport type ", start + 1);
  const block = src.slice(start, end);
  return [...block.matchAll(/type: "([a-z0-9_]+)"/g)].map((m) => m[1]).sort();
}

test("every generated client op is an Op variant in the schema, including set_fallbacks", () => {
  const schema = schemaOps();
  const generated = generatedOps();
  assert.deepEqual(generated, schema);
  assert.ok(schema.includes("set_fallbacks"));
  assert.ok(schema.includes("set_code_mode"));
  assert.equal(new Set(schema).size, schema.length);
});

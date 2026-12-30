import assert from "node:assert/strict";
import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { archive, names, read, transaction, validate } from "./office-sdk.mjs";

test("SDK must be complete, clean and built for the requested revision", () => {
  const commit = "a".repeat(40);
  const packages = Object.fromEntries(names.map(name => [name, { version: "0.8.0", sha256: "b".repeat(64) }]));
  const manifest = { commit, packages };
  validate(manifest, commit);
  assert.throws(() => validate(manifest, "c".repeat(40)));
  assert.throws(() => validate({ ...manifest, dirty: true }, commit));
  assert.equal(archive(manifest, "docx"),
    `https://github.com/Eliseowzy/betteroffice/releases/download/hermesh-sdk-${commit}/docx.tgz`);
  delete packages.docx;
  assert.throws(() => validate(manifest, commit));
});

test("failure restores modified and deleted files and removes newly created packages", t => {
  const dir = mkdtempSync(join(tmpdir(), "office-test-"));
  t.after(() => rmSync(dir, { recursive: true }));
  const paths = ["changed", "deleted", "new"].map(name => join(dir, name));
  writeFileSync(paths[0], "local changes");
  writeFileSync(paths[1], "package");
  assert.throws(() => transaction(paths, () => {
    writeFileSync(paths[0], "updated");
    rmSync(paths[1]);
    writeFileSync(paths[2], "new package");
    throw new Error("test failed");
  }), /test failed/);
  assert.equal(read(paths[0]), "local changes");
  assert.equal(read(paths[1]), "package");
  assert(!existsSync(paths[2]));
});

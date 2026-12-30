import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { existsSync, readFileSync, rmSync, writeFileSync } from "node:fs";

export const repo = "https://github.com/Eliseowzy/betteroffice";
export const sdk = "third_party/betteroffice";
export const names = ["fonts-latin", "fonts", ...["docx", "pptx", "xlsx"].flatMap(f => [f, f + "-i18n", f + "-react"])];
export const engines = ["word", "slide"].map(f => `her/crates/her-${f}/src/lib.rs`);
export const desktop = "apps/desktop/package.json";
export const read = path => readFileSync(path, "utf8");
export const release = sha => `${repo}/releases/download/hermesh-sdk-${sha}`;
export const archive = (manifest, name) => `${release(manifest.commit)}/${name}.tgz`;

export function validate(manifest, sha) {
  assert.match(sha, /^[a-f0-9]{40}$/);
  assert.equal(manifest.commit, sha);
  assert(!manifest.dirty);
  assert.deepEqual(Object.keys(manifest.packages).sort(), [...names].sort());
  for (const name of names) {
    assert.match(manifest.packages[name].version, /^\d+\.\d+\.\d+$/);
    assert.match(manifest.packages[name].sha256, /^[a-f0-9]{64}$/);
  }
}

export function digest(bytes, algorithm = "sha256") {
  return createHash(algorithm).update(bytes).digest(algorithm === "sha512" ? "base64" : "hex");
}

export function transaction(paths, update) {
  const before = new Map(paths.map(path => [path, existsSync(path) ? readFileSync(path) : null]));
  try {
    update();
  } catch (error) {
    for (const [path, data] of before) {
      if (data === null) rmSync(path, { force: true });
      else writeFileSync(path, data);
    }
    throw error;
  }
}

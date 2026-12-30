import assert from "node:assert/strict";
import { archive, desktop, engines, names, read, repo, sdk, validate } from "./office-sdk.mjs";

process.chdir(import.meta.dirname + "/..");
const manifest = JSON.parse(read(sdk + "/manifest.json"));
const sha = manifest.commit;
validate(manifest, sha);
const pins = read("her/Cargo.toml").split("\n").filter(line => line.includes(repo) && line.includes("git ="));
assert(pins.length === 5 && pins.every(line => line.includes(`rev = "${sha}"`)), "Wrong Rust pins");
const crates = read("her/Cargo.lock").split("[[package]]").filter(block => block.includes('name = "betteroffice-'));
assert(crates.length >= pins.length && crates.every(block => block.includes(`source = "git+${repo}?rev=${sha}#${sha}"`)), "Wrong Rust lock");
for (const file of engines) assert(read(file).includes(`"betteroffice ${sha.slice(0, 9)}"`), file);
const deps = JSON.parse(read(desktop)).dependencies;
const overrides = read("pnpm-workspace.yaml");
const lock = read("pnpm-lock.yaml").split("\n");
for (const name of names) {
  const info = manifest.packages[name];
  const url = archive(manifest, name);
  const dep = "@betteroffice/" + name;
  if (dep in deps) assert.equal(deps[dep], info.version, dep);
  assert(overrides.includes(`"${dep}": ${url}\n`), dep);
  const index = lock.indexOf(`  '${dep}@${url}':`);
  assert(index >= 0, dep);
  assert.match(info.sha512, /^[A-Za-z0-9+/]{86}==$/);
  assert.equal(lock[index + 1], `    resolution: {integrity: sha512-${info.sha512}, tarball: ${url}}`, dep);
  assert.equal(lock[index + 2], "    version: " + info.version, dep);
}
console.log("Office SDK verified", sha);

import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { copyFileSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { setTimeout as delay } from "node:timers/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { archive, desktop, digest, engines, names, read, release, repo, sdk, transaction, validate } from "./office-sdk.mjs";

const source = resolve(process.argv[2]);
const root = resolve(import.meta.dirname, "..");
process.chdir(root);
const run = (cwd, command, ...args) => execFileSync(command, args, { cwd, stdio: "inherit" });
const git = (...args) => execFileSync("git", args, { cwd: source, encoding: "utf8" }).trim();
const tmp = mkdtempSync(join(tmpdir(), "hermesh-sdk-"));
const checkout = join(tmp, "source");
const curl = ["-fsSL", "--retry", "5", "--retry-all-errors", "--connect-timeout", "15"];

async function download(sha) {
  const url = release(sha) + "/manifest.json";
  const file = join(tmp, "manifest.json");
  for (;;) {
    const status = execFileSync("curl", ["-sSL", "--retry", "5", "--retry-all-errors", "--connect-timeout", "15", "-o", file, "-w", "%{http_code}", url], { encoding: "utf8" });
    if (status === "200") break;
    assert.equal(status, "404", "Cannot read SDK release");
    const api = "https://api.github.com/repos/Eliseowzy/betteroffice/actions/workflows/hermesh-sdk.yml/runs";
    const { workflow_runs: [job] } = JSON.parse(execFileSync("curl", [...curl, api + "?per_page=1&head_sha=" + sha], { encoding: "utf8" }));
    assert(job && job.status !== "completed", "SDK missing: " + (job?.html_url ?? url));
    console.log("Waiting for SDK", job.html_url, job.status);
    await delay(60000);
  }
  const manifest = JSON.parse(read(file));
  validate(manifest, sha);
  run(tmp, "curl", ...curl, "--parallel", "--parallel-max", "4",
    ...names.flatMap(name => ["-o", name + ".tgz", archive(manifest, name)]));
  for (const name of names) {
    const info = manifest.packages[name];
    const path = join(tmp, name + ".tgz");
    const bytes = readFileSync(path);
    assert.equal(digest(bytes), info.sha256, name);
    const packed = JSON.parse(execFileSync("tar", ["-xOf", path, "package/package.json"], { encoding: "utf8" }));
    assert.equal(packed.name, "@betteroffice/" + name);
    assert.equal(packed.version, info.version);
    assert.equal(info.version, JSON.parse(read(join(checkout, "packages", name, "package.json"))).version);
    info.sha512 = digest(bytes, "sha512");
    delete info.key;
  }
  return manifest;
}

function update(manifest) {
  const sha = manifest.commit;
  const edit = (file, fn) => writeFileSync(file, fn(read(file)));
  edit("her/Cargo.toml", s => s.replaceAll(/(git = "https:\/\/github.com\/Eliseowzy\/betteroffice", rev = ")[a-f0-9]{40}/g, (_, prefix) => prefix + sha));
  for (const path of engines) edit(path, s => s.replace(/"betteroffice [a-f0-9]{9}"/, `"betteroffice ${sha.slice(0, 9)}"`));
  edit(desktop, s => s.replaceAll(/("@betteroffice\/([^"]+)": )"[^"]+"/g, (_, prefix, name) => prefix + JSON.stringify(manifest.packages[name].version)));
  edit("pnpm-workspace.yaml", s => s.replaceAll(/("@betteroffice\/([^"]+)": ).+/g, (_, prefix, name) => prefix + archive(manifest, name)));
  writeFileSync(sdk + "/manifest.json", JSON.stringify(manifest, null, 2) + "\n");
  copyFileSync(join(checkout, "LICENSE"), sdk + "/LICENSE");
  run(root, "pnpm", "install", "--lockfile-only", "--no-frozen-lockfile");
  // pnpm can omit integrity when it resolves a tarball from its local store.
  edit("pnpm-lock.yaml", lock => {
    for (const name of names) {
      const url = archive(manifest, name);
      lock = lock.replace(`resolution: {tarball: ${url}}`,
        `resolution: {integrity: sha512-${manifest.packages[name].sha512}, tarball: ${url}}`);
    }
    return lock;
  });
  run("her", "cargo", "check", "-p", "her-word", "-p", "her-slide", "-p", "her-sheet");
  run(root, "make", "test-office", "BETTEROFFICE_DIR=" + checkout);
}

try {
  git("fetch", "--no-tags", repo, "refs/heads/main");
  const sha = git("rev-parse", "FETCH_HEAD");
  console.log("BetterOffice", JSON.parse(read(sdk + "/manifest.json")).commit, "→", sha);
  run(source, "git", "worktree", "add", "--detach", checkout, sha);
  const manifest = await download(sha);
  run(checkout, "bun", "install", "--frozen-lockfile");
  const paths = ["her/Cargo.toml", "her/Cargo.lock", ...engines, desktop, "pnpm-workspace.yaml", "pnpm-lock.yaml",
    sdk + "/LICENSE", sdk + "/manifest.json"];
  try {
    transaction(paths, () => update(manifest));
  } catch (error) {
    console.error("Restored Office files after failed update");
    run(root, "pnpm", "install", "--frozen-lockfile");
    throw error;
  }
  console.log("BetterOffice verified", sha);
} finally {
  if (existsSync(join(checkout, ".git"))) run(source, "git", "worktree", "remove", "--force", checkout);
  rmSync(tmp, { recursive: true, force: true });
}

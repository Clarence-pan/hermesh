// 分叉版应用图标的生成入口。
// python 画出桌面 / iOS 的 Icon Composer 图层；这里再用同一张桌面图层
// 生成 Chrome 扩展图标，并在 --check 时校验 .ico / .icns 容器。
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { appIconPNG, windowsIcons } from "./windows-icons.mjs";

const here = import.meta.dirname;
const root = path.resolve(here, "../../..");
const check = process.argv.includes("--check");
const pyArgs = [path.join(here, "forked-icon.py"), ...process.argv.slice(2).filter((arg) => arg !== "--check")];
if (check) pyArgs.push("--check");

const py = spawnSync("python3", pyArgs, { stdio: "inherit" });
if (py.status !== 0) process.exit(py.status ?? 1);

const iconDir = path.join(root, "her/apps/chrome-extension/icons");
let failed = false;
for (const size of [16, 32, 48, 128]) {
  const png = appIconPNG(size);
  const file = path.join(iconDir, `${size}.png`);
  if (check) {
    const cur = fs.readFileSync(file);
    if (!cur.equals(png)) {
      console.error(`${file} does not match appIconPNG(${size})`);
      failed = true;
    }
  } else {
    fs.writeFileSync(file, png);
    console.log(`wrote her/apps/chrome-extension/icons/${size}.png (${png.length} bytes)`);
  }
}

// 打包时才会调用 windowsIcons / actool。这里在临时文件上确认容器结构。
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "hermesh-icon-"));
try {
  const ico = path.join(tmp, "Hermesh.ico");
  windowsIcons(ico);
  checkIco(fs.readFileSync(ico));
  const icns = path.join(tmp, "AppIcon.icns");
  fs.writeFileSync(icns, makeIcns());
  checkIcns(fs.readFileSync(icns));
  if (failed) process.exit(1);
  console.log(check ? "chrome icons, ico and icns match" : "checked ico and icns");
} finally {
  fs.rmSync(tmp, { recursive: true, force: true });
}

/** Vista 及之后的 PNG 型 .ico：图标数量、尺寸和偏移要能对上。 */
function checkIco(buf) {
  if (buf.readUInt16LE(0) !== 0 || buf.readUInt16LE(2) !== 1) throw new Error("ico magic");
  const count = buf.readUInt16LE(4);
  const expect = [16, 24, 32, 48, 64, 128, 256];
  if (count !== expect.length) throw new Error(`ico count ${count}`);
  let cursor = 6 + 16 * count;
  for (let i = 0; i < count; i++) {
    const e = 6 + 16 * i;
    const size = buf[e] === 0 ? 256 : buf[e];
    if (size !== expect[i] || buf[e + 1] !== buf[e]) throw new Error(`ico size ${size}`);
    if (buf.readUInt16LE(e + 4) !== 1 || buf.readUInt16LE(e + 6) !== 32) throw new Error("ico planes");
    const len = buf.readUInt32LE(e + 8);
    const off = buf.readUInt32LE(e + 12);
    if (off !== cursor || off + len > buf.length) throw new Error("ico directory");
    if (buf.toString("latin1", off, off + 8) !== "\x89PNG\r\n\x1a\n") throw new Error("ico entry is not a PNG");
    cursor += len;
  }
  if (cursor !== buf.length) throw new Error("ico trailing bytes");
}

/** actool 在 Linux 上不可用。这里用 PNG 图标块拼一个可读的 .icns，只验证容器。 */
function makeIcns() {
  const types = [[16, "icp4"], [32, "icp5"], [64, "icp6"], [128, "ic07"], [256, "ic08"], [512, "ic09"], [1024, "ic10"]];
  const chunks = types.map(([size, type]) => {
    const png = appIconPNG(size);
    const head = Buffer.alloc(8);
    head.write(type, 0, "latin1");
    head.writeUInt32BE(8 + png.length, 4);
    return Buffer.concat([head, png]);
  });
  const body = Buffer.concat(chunks);
  const head = Buffer.alloc(8);
  head.write("icns", 0, "latin1");
  head.writeUInt32BE(8 + body.length, 4);
  return Buffer.concat([head, body]);
}

function checkIcns(buf) {
  if (buf.toString("latin1", 0, 4) !== "icns") throw new Error("icns magic");
  const total = buf.readUInt32BE(4);
  if (total !== buf.length) throw new Error("icns length");
  let pos = 8;
  const seen = [];
  while (pos < buf.length) {
    const type = buf.toString("latin1", pos, pos + 4);
    const len = buf.readUInt32BE(pos + 4);
    if (len < 8 || pos + len > buf.length) throw new Error(`icns chunk ${type}`);
    if (buf.toString("latin1", pos + 8, pos + 16) !== "\x89PNG\r\n\x1a\n") throw new Error(`${type} is not a PNG`);
    seen.push(type);
    pos += len;
  }
  if (seen.join(",") !== "icp4,icp5,icp6,ic07,ic08,ic09,ic10") throw new Error(`icns types ${seen}`);
}

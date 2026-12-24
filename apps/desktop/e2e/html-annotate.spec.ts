import { expect, test, type ElectronApplication, type Page } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import { launch, sessionList } from "./app";

const artifacts = process.env.HERMESH_SCREENS || "/opt/cursor/artifacts";

async function open(page: Page, title: string) {
  await (await sessionList(page)).getByText(title, { exact: true }).click();
  await expect(page.getByRole("heading", { name: title })).toBeVisible();
}

async function inPage<T>(app: ElectronApplication, script: string): Promise<T | null> {
  return app.evaluate(async ({ webContents }, js) => {
    const wc = webContents.getAllWebContents().find((w) => w.getURL().startsWith("hermesh-file:") && !w.isLoading());
    return wc ? wc.executeJavaScript(js).catch(() => null) : null;
  }, script) as Promise<T | null>;
}

async function inOverlay<T>(app: ElectronApplication, script: string): Promise<T | null> {
  return app.evaluate(async ({ webContents }, js) => {
    const wc = webContents.getAllWebContents().find((w) => w.getURL().includes("annotate-overlay") && !w.isLoading());
    return wc ? wc.executeJavaScript(js).catch(() => null) : null;
  }, script) as Promise<T | null>;
}

/** Playwright 的 page.mouse 打在主窗口页面上，到不了盖在预览上的 overlay WebContentsView。 */
async function overlayMouse(app: ElectronApplication, type: "mouseMove" | "mouseDown" | "mouseUp", x: number, y: number) {
  await app.evaluate(({ webContents }, ev) => {
    const wc = webContents.getAllWebContents().find((w) => w.getURL().includes("annotate-overlay") && !w.isDestroyed());
    if (!wc) throw new Error("annotate overlay missing");
    wc.sendInputEvent(ev);
  }, { type, x: Math.round(x), y: Math.round(y), button: "left" as const, clickCount: 1 });
}

async function overlayClick(app: ElectronApplication, x: number, y: number) {
  await overlayMouse(app, "mouseMove", x, y);
  await overlayMouse(app, "mouseDown", x, y);
  await overlayMouse(app, "mouseUp", x, y);
}

async function probeReady(app: ElectronApplication) {
  return app.evaluate(async ({ webContents }) => {
    const wc = webContents.getAllWebContents().find((w) => w.getURL().startsWith("hermesh-file:") && !w.isLoading());
    if (!wc) return false;
    try {
      return await wc.executeJavaScriptInIsolatedWorld(1000, [{ code: "!!(window.__hermeshProbe && window.__hermeshProbe.hit)" }]);
    } catch {
      return false;
    }
  });
}

async function windowShot(app: ElectronApplication, name: string) {
  fs.mkdirSync(artifacts, { recursive: true });
  const png = await app.evaluate(async ({ BrowserWindow }) => {
    const win = BrowserWindow.getAllWindows()[0];
    return win ? (await win.capturePage()).toPNG().toString("base64") : "";
  });
  if (png) fs.writeFileSync(path.join(artifacts, `${name}.png`), Buffer.from(png, "base64"));
}

/** 窗口 capturePage 不含 WebContentsView，把预览和 overlay 叠回窗口图上。 */
async function annotateShot(app: ElectronApplication, page: Page, name: string) {
  fs.mkdirSync(artifacts, { recursive: true });
  const data = await app.evaluate(async ({ BrowserWindow, WebContentsView, webContents }) => {
    const win = BrowserWindow.getAllWindows()[0];
    if (!win) return null;
    let bounds: { x: number; y: number; width: number; height: number } | null = null;
    for (const v of win.contentView.children) {
      if (v instanceof WebContentsView && v.webContents.getURL().startsWith("hermesh-file:")) bounds = v.getBounds();
    }
    const preview = webContents.getAllWebContents().find((w) => w.getURL().startsWith("hermesh-file:"));
    const overlay = webContents.getAllWebContents().find((w) => w.getURL().includes("annotate-overlay"));
    if (!preview || !overlay || !bounds) return null;
    return {
      win: (await win.capturePage()).toDataURL(),
      preview: (await preview.capturePage()).toDataURL(),
      overlay: (await overlay.capturePage()).toDataURL(),
      bounds,
    };
  });
  if (!data) return windowShot(app, name);
  const png = await page.evaluate(async (shot) => {
    const load = (src: string) => new Promise<HTMLImageElement>((resolve, reject) => {
      const img = new Image();
      img.onload = () => resolve(img);
      img.onerror = () => reject(new Error("shot"));
      img.src = src;
    });
    const win = await load(shot.win);
    const preview = await load(shot.preview);
    const overlay = await load(shot.overlay);
    const canvas = document.createElement("canvas");
    canvas.width = win.width;
    canvas.height = win.height;
    const ctx = canvas.getContext("2d")!;
    ctx.drawImage(win, 0, 0);
    const sx = win.width / window.innerWidth;
    const sy = win.height / window.innerHeight;
    ctx.drawImage(preview, shot.bounds.x * sx, shot.bounds.y * sy, shot.bounds.width * sx, shot.bounds.height * sy);
    ctx.drawImage(overlay, shot.bounds.x * sx, shot.bounds.y * sy, shot.bounds.width * sx, shot.bounds.height * sy);
    return canvas.toDataURL("image/png").split(",")[1] ?? "";
  }, data);
  if (png) fs.writeFileSync(path.join(artifacts, `${name}.png`), Buffer.from(png, "base64"));
}

function pngSize(buf: Buffer) {
  return { w: buf.readUInt32BE(16), h: buf.readUInt32BE(20) };
}

test("HTML preview multi-point annotation stays off the page DOM and sends numbered screenshots", async () => {
  test.setTimeout(180_000);
  const { app, page } = await launch();
  try {
    await open(page, "文件预览");
    const log = page.getByRole("log", { name: "对话" });
    await log.locator('[data-testid=file-tag][data-path="docs/demo.html"]').click();
    const panel = page.getByTestId("side-panel");
    await expect(panel.getByTestId("panel-page")).toBeVisible();
    await expect.poll(() => inPage<string>(app, "document.getElementById('t')?.textContent ?? ''"), { timeout: 20_000 }).not.toBe("");

    const snapDom = () => inPage<string>(app, "JSON.stringify({ html: document.documentElement.outerHTML, kids: document.documentElement.childElementCount })");
    await expect.poll(snapDom, { timeout: 20_000 }).toBeTruthy();
    const before = JSON.parse((await snapDom())!) as { html: string; kids: number };

    await panel.getByTestId("html-annotate-toggle").click();
    await expect(panel.getByTestId("html-annotate-toggle")).toHaveAttribute("aria-pressed", "true");
    await expect.poll(() => inOverlay<boolean>(app, "!!document.querySelector('[data-testid=annotate-overlay]')")).toBe(true);
    await expect.poll(() => probeReady(app), { timeout: 10_000 }).toBe(true);

    const rectOf = async (id: string) => {
      const raw = await inPage<string>(app, `(() => { const e = document.getElementById(${JSON.stringify(id)}); const b = e.getBoundingClientRect(); return JSON.stringify({ x: b.x, y: b.y, w: b.width, h: b.height }); })()`);
      expect(raw).toBeTruthy();
      return JSON.parse(raw!) as { x: number; y: number; w: number; h: number };
    };
    const clickEl = async (id: string) => {
      const r = await rectOf(id);
      await overlayClick(app, r.x + r.w / 2, r.y + r.h / 2);
    };
    const saveComment = async (text: string) => {
      await expect.poll(() => inOverlay<boolean>(app, "!!document.querySelector('[data-testid=annotate-comment]')")).toBe(true);
      await inOverlay(app, `(() => { const t = document.querySelector('[data-testid=annotate-comment]'); t.value = ${JSON.stringify(text)}; t.dispatchEvent(new Event('input', { bubbles: true })); document.querySelector('[data-testid=annotate-save]').click(); })()`);
      await expect.poll(() => inOverlay<number>(app, "document.querySelectorAll('[data-testid=annotate-pin]').length")).toBeGreaterThan(0);
    };

    await clickEl("t");
    await saveComment("把这段标题改成更短的欢迎语");
    await clickEl("b");
    await saveComment("按钮改成主色并加大点击区域");

    const p = await rectOf("t");
    await overlayMouse(app, "mouseMove", p.x, p.y);
    await overlayMouse(app, "mouseDown", p.x, p.y);
    await overlayMouse(app, "mouseMove", p.x + Math.max(40, p.w), p.y + Math.max(24, p.h + 20));
    await overlayMouse(app, "mouseUp", p.x + Math.max(40, p.w), p.y + Math.max(24, p.h + 20));
    await saveComment("这一块区域整体留白再加大一些");

    await expect.poll(() => inOverlay<number>(app, "document.querySelectorAll('[data-testid=annotate-pin]').length")).toBe(3);
    await overlayClick(app, p.x + 2, p.y + 2);
    await expect.poll(() => inOverlay<boolean>(app, "!!document.querySelector('[data-testid=annotate-comment]')")).toBe(true);
    await overlayMouse(app, "mouseMove", p.x + p.w / 2, p.y + p.h / 2);
    await annotateShot(app, page, "html-annotate-preview");
    await inOverlay(app, "document.querySelector('[data-testid=annotate-cancel]')?.click()");
    await expect.poll(() => inOverlay<boolean>(app, "!!document.querySelector('[data-testid=annotate-comment]')")).toBe(false);

    const after = JSON.parse((await snapDom())!) as { html: string; kids: number };
    expect(after.kids).toBe(before.kids);
    expect(after.html).toBe(before.html);

    const composer = page.getByTestId("thread-composer-input");
    await composer.fill("请按上面三处标注修改这个预览页");
    await expect(page.getByTestId("html-annotate-tray")).toBeVisible();
    await expect(page.getByTestId("html-annotate-card")).toHaveCount(3);
    await annotateShot(app, page, "html-annotate-composer");

    await page.getByTestId("composer-submit-btn").click();
    await expect.poll(async () => page.evaluate(() => (window as unknown as { __hermeshLastSend?: { text: string } }).__hermeshLastSend?.text ?? "")).toContain("[HTML annotations v1]");

    const sent = await page.evaluate(() => (window as unknown as { __hermeshLastSend: { text: string; overview: string; crops: string[]; attachments: { name: string; size: number }[] } }).__hermeshLastSend);
    expect(sent.text).toContain("请按上面三处标注修改这个预览页");
    const json = sent.text.slice(sent.text.indexOf("{"));
    const record = JSON.parse(json) as {
      file: string;
      run: string;
      viewport: { w: number; h: number; dpr: number };
      overview_image: number;
      annotations: { n: number; image: number; comment: string; selector: string; xpath: string; dom_path: string; outer_html: string; text: string; rect: { w: number; h: number } }[];
    };
    expect(record.file).toBe("docs/demo.html");
    expect(record.annotations).toHaveLength(3);
    expect(record.annotations.map((a) => a.comment)).toEqual(["把这段标题改成更短的欢迎语", "按钮改成主色并加大点击区域", "这一块区域整体留白再加大一些"]);
    expect(record.annotations[0]?.selector).toBeTruthy();
    expect(record.annotations[0]?.xpath).toMatch(/^\//);
    expect(record.annotations[0]?.dom_path).toBeTruthy();
    expect(record.annotations[0]?.outer_html.length).toBeGreaterThan(0);
    expect(record.overview_image).toBe(1);
    expect(record.annotations.map((a) => a.image)).toEqual([2, 3, 4]);

    const overview = Buffer.from(sent.overview, "base64");
    const crop = Buffer.from(sent.crops[0]!, "base64");
    expect(overview.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]))).toBe(true);
    expect(crop.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]))).toBe(true);
    expect(pngSize(overview).w).toBeGreaterThan(10);
    expect(pngSize(crop).w).toBeGreaterThan(10);
    fs.mkdirSync(artifacts, { recursive: true });
    fs.writeFileSync(path.join(artifacts, "html-annotate-overview.png"), overview);
    fs.writeFileSync(path.join(artifacts, "html-annotate-crop.png"), crop);
    fs.writeFileSync(path.join(artifacts, "html-annotate-payload.json"), JSON.stringify({ text: sent.text, record, attachments: sent.attachments, overview: pngSize(overview), crop: pngSize(crop) }, null, 2));

    await expect(log.getByTestId("html-annotate-sent")).toBeVisible({ timeout: 20_000 });
    await expect(log.getByTestId("html-annotate-sent-card")).toHaveCount(3);
    await expect(log.getByText("[HTML annotations v1]")).toHaveCount(0);
    await annotateShot(app, page, "html-annotate-sent");
    await annotateShot(app, page, "html-annotate-shots");
  } finally {
    await app.close();
  }
});

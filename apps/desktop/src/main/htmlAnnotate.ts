import { BrowserWindow, WebContentsView, type NativeImage, type WebContents } from "electron";
import path from "node:path";
import type { PageRect } from "../shared/bridge";
import {
  COMMENT_MAX,
  MAX_ANNOTATIONS,
  PROBE_WORLD,
  clip,
  sanitizeAnchor,
  sanitizeHit,
  type HtmlAnchor,
  type HtmlHit,
  type HtmlRect,
} from "../shared/htmlAnnotate";
import { probeSource } from "./htmlAnnotateProbe";
import { devURL, origin } from "./windows";

// HTML 预览上的多点标注：探针在隔离世界，overlay 是盖在预览上的另一层 WebContentsView。

type Draft = { kind: "element" | "region"; hit: HtmlHit; n: number; comment: string; editing?: boolean };
type PinState = HtmlAnchor;

type Session = {
  owner: WebContents;
  win: BrowserWindow;
  preview: WebContentsView;
  overlay: WebContentsView;
  file: string;
  run: string;
  on: boolean;
  visible: boolean;
  pins: PinState[];
  hover: HtmlHit | null;
  draft: Draft | null;
};

const sessions = new Map<WebContents, Session>();
const rounded = (r: PageRect) => ({ x: Math.round(r.x), y: Math.round(r.y), width: Math.max(1, Math.round(r.width)), height: Math.max(1, Math.round(r.height)) });

function overlayURL() {
  return (devURL ?? origin) + "/annotate-overlay.html";
}

function preload(name: string) {
  return path.join(import.meta.dirname, "../preload", name);
}

async function runProbe<T>(wc: WebContents, code: string): Promise<T | null> {
  if (wc.isDestroyed()) return null;
  try {
    return (await wc.executeJavaScriptInIsolatedWorld(PROBE_WORLD, [{ code }])) as T;
  } catch (err) {
    console.error("html annotate probe failed", err);
    return null;
  }
}

async function injectProbe(wc: WebContents) {
  await runProbe(wc, probeSource);
}

function tellOwner(s: Session, payload: unknown) {
  if (!s.owner.isDestroyed()) s.owner.send("html-annotate", payload);
}

function overlayState(s: Session) {
  return {
    pins: s.pins.map((p) => ({ n: p.n, rect: p.rect, stale: p.stale, hidden: p.hidden, comment: p.comment, selector: p.selector, tag: p.tag })),
    hover: s.hover && !s.draft ? { rect: s.hover.rect, tag: s.hover.tag, selector: s.hover.selector } : null,
    draft: s.draft
      ? { kind: s.draft.kind, hit: { rect: s.draft.hit.rect, tag: s.draft.hit.tag, selector: s.draft.hit.selector }, n: s.draft.n, comment: s.draft.comment, editing: s.draft.editing }
      : null,
  };
}

function pushOverlay(s: Session) {
  if (!s.overlay.webContents.isDestroyed()) s.overlay.webContents.send("html-annotate-overlay-state", overlayState(s));
}

function showOverlay(s: Session) {
  const show = s.on && s.visible;
  s.overlay.setVisible(show);
  if (show) {
    s.win.contentView.addChildView(s.overlay);
    s.overlay.setBounds(s.preview.getBounds());
  }
}

async function watchPins(s: Session) {
  await runProbe(s.preview.webContents, `window.__hermeshProbe && window.__hermeshProbe.watch(${JSON.stringify(s.pins.map((p) => ({ n: p.n, kind: p.kind, selector: p.selector, xpath: p.xpath, rect: p.rect, doc_rect: p.doc_rect })))})`);
}

function nextN(s: Session) {
  return s.pins.reduce((m, p) => Math.max(m, p.n), 0) + 1;
}

/** 预览页打开后挂上 overlay，并在隔离世界注入探针。 */
export function attachAnnotate(owner: WebContents, preview: WebContentsView, win: BrowserWindow, file: string, run: string) {
  detachAnnotate(owner);
  const overlay = new WebContentsView({
    webPreferences: {
      preload: preload("annotateOverlay.cjs"),
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
      spellcheck: false,
    },
  });
  overlay.setBackgroundColor("#00000000");
  overlay.setVisible(false);
  const s: Session = { owner, win, preview, overlay, file, run, on: false, visible: true, pins: [], hover: null, draft: null };
  sessions.set(owner, s);

  const wc = preview.webContents;
  wc.on("did-finish-load", () => {
    void injectProbe(wc).then(async () => {
      if (s.on) await runProbe(wc, "window.__hermeshProbe && window.__hermeshProbe.setMode(true)");
      await watchPins(s);
    });
  });
  wc.ipc.on("html-annotate-probe", (_e, payload: unknown) => {
    if (sessions.get(owner) !== s) return;
    onProbe(s, payload);
  });
  overlay.webContents.ipc.on("html-annotate-overlay", (_e, payload: unknown) => {
    if (sessions.get(owner) !== s) return;
    void onOverlay(s, payload);
  });
  void overlay.webContents.loadURL(overlayURL()).catch((err: unknown) => {
    console.error("html annotate overlay failed to load", err);
  });
}

export function detachAnnotate(owner: WebContents) {
  const s = sessions.get(owner);
  if (!s) return;
  sessions.delete(owner);
  if (!s.win.isDestroyed()) {
    try {
      s.win.contentView.removeChildView(s.overlay);
    } catch {
      /* 窗口已拆 */
    }
  }
  if (!s.overlay.webContents.isDestroyed()) s.overlay.webContents.close();
  tellOwner(s, { kind: "closed" });
}

export function placeAnnotate(owner: WebContents, rect: PageRect | null) {
  const s = sessions.get(owner);
  if (!s) return;
  s.visible = rect !== null;
  if (rect) {
    const b = rounded(rect);
    s.overlay.setBounds(b);
  }
  showOverlay(s);
}

export function previewOf(owner: WebContents) {
  return sessions.get(owner) ?? null;
}

function onProbe(s: Session, payload: unknown) {
  if (!payload || typeof payload !== "object") return;
  const o = payload as Record<string, unknown>;
  if (o.kind !== "rects" || !Array.isArray(o.items)) return;
  for (const item of o.items) {
    if (!item || typeof item !== "object") continue;
    const it = item as Record<string, unknown>;
    const pin = s.pins.find((p) => p.n === it.n);
    if (!pin) continue;
    const rect = it.rect && typeof it.rect === "object" ? (it.rect as HtmlRect) : null;
    if (rect && [rect.x, rect.y, rect.w, rect.h].every((n) => typeof n === "number" && Number.isFinite(n))) pin.rect = rect;
    pin.stale = it.stale === true;
    pin.hidden = it.hidden === true;
  }
  pushOverlay(s);
  tellOwner(s, { kind: "pins", pins: s.pins });
}

async function onOverlay(s: Session, payload: unknown) {
  if (!s.on || !payload || typeof payload !== "object") return;
  const o = payload as Record<string, unknown>;
  const kind = o.kind;
  if (kind === "ready") {
    pushOverlay(s);
    return;
  }
  if (kind === "hover-end") {
    s.hover = null;
    pushOverlay(s);
    return;
  }
  if (kind === "hover" && typeof o.x === "number" && typeof o.y === "number") {
    const hit = sanitizeHit(await runProbe(s.preview.webContents, `window.__hermeshProbe && window.__hermeshProbe.hit(${o.x}, ${o.y})`));
    s.hover = hit;
    pushOverlay(s);
    return;
  }
  if (kind === "click" && typeof o.x === "number" && typeof o.y === "number") {
    const hit = sanitizeHit(await runProbe(s.preview.webContents, `window.__hermeshProbe && window.__hermeshProbe.hit(${o.x}, ${o.y})`));
    if (!hit || s.pins.length >= MAX_ANNOTATIONS) return;
    s.draft = { kind: "element", hit, n: nextN(s), comment: "" };
    s.hover = hit;
    pushOverlay(s);
    return;
  }
  if (kind === "region" && [o.x, o.y, o.w, o.h].every((n) => typeof n === "number" && Number.isFinite(n))) {
    const hit = sanitizeHit(await runProbe(s.preview.webContents, `window.__hermeshProbe && window.__hermeshProbe.region(${o.x}, ${o.y}, ${o.w}, ${o.h})`));
    if (!hit || s.pins.length >= MAX_ANNOTATIONS) return;
    s.draft = { kind: "region", hit, n: nextN(s), comment: "" };
    pushOverlay(s);
    return;
  }
  if (kind === "wheel") {
    const wc = s.preview.webContents;
    if (!wc.isDestroyed()) {
      wc.sendInputEvent({
        type: "mouseWheel",
        x: Math.round(Number(o.x) || 0),
        y: Math.round(Number(o.y) || 0),
        deltaX: Math.round(Number(o.dx) || 0),
        deltaY: Math.round(Number(o.dy) || 0),
        canScroll: true,
      } as Electron.MouseWheelInputEvent);
    }
    return;
  }
  if (kind === "cancel") {
    s.draft = null;
    pushOverlay(s);
    return;
  }
  if (kind === "delete" && typeof o.n === "number") {
    s.pins = s.pins.filter((p) => p.n !== o.n).map((p, i) => ({ ...p, n: i + 1 }));
    s.draft = null;
    await watchPins(s);
    await publishPins(s);
    return;
  }
  if (kind === "save") {
    const comment = clip(o.comment, COMMENT_MAX);
    if (o.editing && typeof o.n === "number") {
      const pin = s.pins.find((p) => p.n === o.n);
      if (pin) pin.comment = comment;
    } else if (s.draft) {
      s.pins.push({ ...s.draft.hit, n: s.draft.n, comment, kind: s.draft.kind });
    }
    s.draft = null;
    await watchPins(s);
    await publishPins(s);
  }
}

export async function setAnnotateMode(owner: WebContents, on: boolean) {
  const s = sessions.get(owner);
  if (!s) return false;
  s.on = on;
  s.draft = null;
  s.hover = null;
  await injectProbe(s.preview.webContents);
  await runProbe(s.preview.webContents, `window.__hermeshProbe && window.__hermeshProbe.setMode(${on ? "true" : "false"})`);
  if (on) await watchPins(s);
  showOverlay(s);
  pushOverlay(s);
  tellOwner(s, { kind: "mode", on });
  return true;
}

export async function clearAnnotations(owner: WebContents) {
  const s = sessions.get(owner);
  if (!s) return;
  s.pins = [];
  s.draft = null;
  await watchPins(s);
  await publishPins(s);
}

export async function syncAnnotations(owner: WebContents, pins: unknown) {
  const s = sessions.get(owner);
  if (!s || !Array.isArray(pins)) return;
  s.pins = pins.map(sanitizeAnchor).filter((p): p is HtmlAnchor => !!p).slice(0, MAX_ANNOTATIONS);
  await watchPins(s);
  pushOverlay(s);
}

function padRect(r: HtmlRect, pad: number, maxW: number, maxH: number) {
  const x = Math.max(0, Math.floor(r.x - pad));
  const y = Math.max(0, Math.floor(r.y - pad));
  const w = Math.min(maxW - x, Math.ceil(r.w + pad * 2));
  const h = Math.min(maxH - y, Math.ceil(r.h + pad * 2));
  return { x, y, width: Math.max(1, w), height: Math.max(1, h) };
}

/** Electron 44 的 capturePage 像素尺寸；46 起 getSize 是 DIP。用视图宽度判断该不该乘缩放。 */
function shotScale(shot: NativeImage, viewW: number) {
  const w = shot.getSize().width;
  if (viewW > 0 && w / viewW > 1.25) return w / viewW;
  return shot.getScaleFactors()[0] ?? 1;
}

function cropPin(shot: NativeImage, pin: HtmlAnchor, scale: number) {
  const size = shot.getSize();
  const rect = padRect({ x: pin.rect.x * scale, y: pin.rect.y * scale, w: pin.rect.w * scale, h: pin.rect.h * scale }, 16 * scale, size.width, size.height);
  return shot.crop(rect);
}

async function cropShots(s: Session) {
  if (s.preview.webContents.isDestroyed() || !s.pins.length) return [];
  const shot = await s.preview.webContents.capturePage();
  const scale = shotScale(shot, s.preview.getBounds().width);
  return s.pins.map((pin) => ({ n: pin.n, png: Buffer.from(cropPin(shot, pin, scale).toPNG()).toString("base64") }));
}

async function publishPins(s: Session) {
  const shots = await cropShots(s);
  pushOverlay(s);
  tellOwner(s, { kind: "pins", pins: s.pins, file: s.file, run: s.run, shots });
}

/** 从预览 WebContents 截干净图；overview 由调用方在离屏 canvas 上叠编号。 */
export async function captureAnnotations(owner: WebContents) {
  const s = sessions.get(owner);
  if (!s || s.preview.webContents.isDestroyed()) return null;
  const wc = s.preview.webContents;
  const bounds = s.preview.getBounds();
  const shot = await wc.capturePage();
  const dpr = shotScale(shot, bounds.width);
  const clean = shot.toPNG();
  const crops: { n: number; png: Uint8Array }[] = [];
  for (const pin of s.pins) {
    crops.push({ n: pin.n, png: new Uint8Array(cropPin(shot, pin, dpr).toPNG()) });
  }
  return {
    file: s.file,
    run: s.run,
    viewport: { w: bounds.width, h: bounds.height, dpr },
    clean: new Uint8Array(clean),
    crops,
    pins: s.pins,
  };
}

export function annotatePreloadPath() {
  return preload("annotateProbe.cjs");
}

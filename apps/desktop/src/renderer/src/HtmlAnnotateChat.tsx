import { useSyncExternalStore } from "react";
import "./her/preview/preview.css";
import { useTranslation } from "react-i18next";
import { Icon } from "./icons";
import { sanitizeAnchor, type HtmlAnchor } from "../../shared/htmlAnnotate";
import { partFromHit, type HtmlAnnotPart } from "./htmlAnnotations";

type Store = {
  session: string;
  file: string;
  run: string;
  on: boolean;
  parts: HtmlAnnotPart[];
};

const empty: Store = { session: "", file: "", run: "", on: false, parts: [] };
let state: Store = empty;
const listeners = new Set<() => void>();

function emit() {
  listeners.forEach((l) => l());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function htmlAnnotateState() {
  return state;
}

export function useHtmlAnnotate() {
  return useSyncExternalStore(subscribe, htmlAnnotateState);
}

export function bindHtmlAnnotate(session: string) {
  if (state.session === session) return;
  state = { ...empty, session };
  emit();
  void window.hermesh?.setHtmlAnnotateMode(false);
}

export function setHtmlAnnotateFile(file: string, run: string) {
  state = { ...state, file, run };
  emit();
}

export async function toggleHtmlAnnotate(on?: boolean) {
  const next = on ?? !state.on;
  const ok = await window.hermesh?.setHtmlAnnotateMode(next);
  state = { ...state, on: ok ? next : false };
  emit();
}

export async function clearHtmlAnnotations() {
  await window.hermesh?.clearHtmlAnnotations();
  state = { ...state, parts: [] };
  emit();
}

export function updateHtmlAnnotation(n: number, comment: string) {
  state = { ...state, parts: state.parts.map((p) => (p.n === n ? { ...p, comment } : p)) };
  emit();
  void window.hermesh?.syncHtmlAnnotations(state.parts);
}

export function removeHtmlAnnotation(n: number) {
  const parts = state.parts.filter((p) => p.n !== n).map((p, i) => ({ ...p, n: i + 1 }));
  state = { ...state, parts };
  emit();
  void window.hermesh?.syncHtmlAnnotations(parts);
}

export function restoreHtmlAnnotations(parts: HtmlAnnotPart[]) {
  state = { ...state, parts };
  emit();
  void window.hermesh?.syncHtmlAnnotations(parts);
}

export function takeHtmlAnnotations() {
  const parts = state.parts;
  state = { ...state, parts: [] };
  emit();
  void window.hermesh?.syncHtmlAnnotations([]);
  return parts;
}

function applyPins(pins: unknown[], file?: string, run?: string, shots?: { n: number; png: string }[]) {
  const parts = pins
    .map(sanitizeAnchor)
    .filter((p): p is HtmlAnchor => !!p)
    .map((p) => {
      const prev = state.parts.find((x) => x.n === p.n);
      const shot = shots?.find((s) => s.n === p.n);
      return { ...partFromHit(p, p.n, p.comment || prev?.comment || "", { file: file ?? state.file, run: run ?? state.run }, p.kind), png: shot?.png ?? prev?.png, overview: prev?.overview };
    });
  state = { ...state, parts, file: file ?? state.file, run: run ?? state.run };
  emit();
}

let listening = false;
export function listenHtmlAnnotate() {
  if (listening || !window.hermesh?.onHtmlAnnotate) return;
  listening = true;
  window.hermesh.onHtmlAnnotate((e) => {
    if (e.kind === "closed") {
      state = { ...state, on: false };
      emit();
    } else if (e.kind === "mode") {
      state = { ...state, on: e.on };
      emit();
    } else if (e.kind === "pins") applyPins(e.pins, e.file, e.run, e.shots);
  });
}

async function blobPng(data: Uint8Array) {
  let s = "";
  for (const b of data) s += String.fromCharCode(b);
  return btoa(s);
}

/** 把干净预览图叠上编号图钉，得到发给 agent 的 overview。 */
export async function compositeOverview(clean: Uint8Array, pins: HtmlAnchor[], dpr: number): Promise<Uint8Array> {
  const blob = new Blob([clean as BlobPart], { type: "image/png" });
  const bmp = await createImageBitmap(blob);
  const canvas = document.createElement("canvas");
  canvas.width = bmp.width;
  canvas.height = bmp.height;
  const ctx = canvas.getContext("2d")!;
  ctx.drawImage(bmp, 0, 0);
  for (const p of pins) {
    if (p.hidden) continue;
    const x = p.rect.x * dpr;
    const y = p.rect.y * dpr;
    const w = p.rect.w * dpr;
    const h = p.rect.h * dpr;
    ctx.strokeStyle = "#2563eb";
    ctx.lineWidth = Math.max(2, 2 * dpr);
    ctx.strokeRect(x, y, w, h);
    ctx.fillStyle = "#2563eb";
    ctx.beginPath();
    ctx.arc(x, y, 10 * dpr, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = "#fff";
    ctx.font = `bold ${11 * dpr}px sans-serif`;
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillText(String(p.n), x, y);
  }
  const out = await new Promise<Blob>((resolve, reject) => canvas.toBlob((b) => (b ? resolve(b) : reject(new Error("overview"))), "image/png"));
  return new Uint8Array(await out.arrayBuffer());
}

export async function captureHtmlAnnotParts(): Promise<{ parts: HtmlAnnotPart[]; viewport: { w: number; h: number; dpr: number } } | null> {
  const cap = (await window.hermesh?.captureHtmlAnnotations()) as
    | { file: string; run: string; viewport: { w: number; h: number; dpr: number }; clean: Uint8Array; crops: { n: number; png: Uint8Array }[]; pins: HtmlAnchor[] }
    | null
    | undefined;
  if (!cap || !state.parts.length) return null;
  const overview = await compositeOverview(cap.clean, cap.pins, cap.viewport.dpr);
  const overview64 = await blobPng(overview);
  const parts: HtmlAnnotPart[] = [];
  for (const p of state.parts) {
    const crop = cap.crops.find((c) => c.n === p.n);
    parts.push({ ...p, file: cap.file, run: cap.run, png: crop ? await blobPng(crop.png) : undefined, overview: overview64 });
  }
  return { parts, viewport: cap.viewport };
}

export function HtmlAnnotateDraft() {
  const { t } = useTranslation("session");
  const s = useHtmlAnnotate();
  if (!s.parts.length) return null;
  return (
    <div className="pdf-cards html-ann-cards" data-testid="html-annotate-tray">
      {s.parts.map((p) => (
        <div className="pdf-card" key={p.n} data-testid="html-annotate-card">
          <button type="button" title={p.selector}>
            {p.png && <img src={"data:image/png;base64," + p.png} alt="" />}
            <span>
              <b>
                #{p.n} {p.selector || p.tag}
              </b>
              {p.comment || p.text || t("files.annotate")}
            </span>
          </button>
          <button type="button" aria-label={t("files.annotateEdit")} data-testid="html-annotate-edit" onClick={() => {
            const next = window.prompt(t("files.annotateComment"), p.comment);
            if (next !== null) updateHtmlAnnotation(p.n, next);
          }}>
            <Icon name="mark" />
          </button>
          <button type="button" aria-label={t("files.annotateRemove")} data-testid="html-annotate-remove" onClick={() => removeHtmlAnnotation(p.n)}>
            <Icon name="x" />
          </button>
        </div>
      ))}
    </div>
  );
}

export function HtmlAnnotateCards({ record, attachments, urls }: { record: { annotations: { n: number; image: number; comment: string; selector: string; text: string }[]; overview_image: number; file: string }; attachments: { blobSha256: string }[]; urls: Record<string, string | null | undefined> }) {
  const overview = attachments[record.overview_image - 1];
  const overviewUrl = overview ? urls[overview.blobSha256] : undefined;
  return (
    <div className="pdf-cards html-ann-cards" data-testid="html-annotate-sent">
      {overviewUrl && <img className="html-ann-overview" src={overviewUrl} alt="" data-testid="html-annotate-overview" />}
      {record.annotations.map((a) => {
        const pic = attachments[a.image - 1];
        const url = pic ? urls[pic.blobSha256] : undefined;
        return (
          <div className="pdf-card" key={a.n} data-testid="html-annotate-sent-card">
            <button type="button">
              {url && <img src={url} alt="" />}
              <span>
                <b>
                  #{a.n} {a.selector}
                </b>
                {a.comment || a.text}
              </span>
            </button>
          </div>
        );
      })}
    </div>
  );
}

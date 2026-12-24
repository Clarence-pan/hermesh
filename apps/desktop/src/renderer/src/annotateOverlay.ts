/** 标注 overlay：悬停框、编号图钉、拖拽框选与评论气泡。页面本身不注入任何节点。 */

type Rect = { x: number; y: number; w: number; h: number };
type Pin = { n: number; rect: Rect; stale?: boolean; hidden?: boolean; comment?: string; selector?: string; tag?: string };
type Hover = { rect: Rect; tag: string; selector: string } | null;
type Draft = { kind: "element" | "region"; hit: { rect: Rect; tag: string; selector: string }; n: number; comment: string; editing?: boolean };

type OverlayApi = {
  send(msg: unknown): void;
  onState(cb: (v: unknown) => void): () => void;
};

const api = (window as unknown as { annotateOverlay: OverlayApi }).annotateOverlay;
const stage = document.getElementById("stage")!;

let pins: Pin[] = [];
let hover: Hover = null;
let drag: { x: number; y: number; x2: number; y2: number } | null = null;
let draft: Draft | null = null;
let down: { x: number; y: number } | null = null;

function el(tag: string, cls: string) {
  const n = document.createElement(tag);
  n.className = cls;
  return n;
}

function place(node: HTMLElement, r: Rect) {
  node.style.left = `${r.x}px`;
  node.style.top = `${r.y}px`;
  node.style.width = `${Math.max(0, r.w)}px`;
  node.style.height = `${Math.max(0, r.h)}px`;
}

function popPos(r: Rect) {
  const x = Math.min(Math.max(8, r.x + r.w + 8), Math.max(8, innerWidth - 248));
  const y = Math.min(Math.max(8, r.y), Math.max(8, innerHeight - 140));
  return { x, y };
}

function render() {
  stage.replaceChildren();
  for (const p of pins) {
    if (p.hidden) continue;
    const box = el("div", "box" + (p.stale ? " stale" : ""));
    place(box, p.rect);
    stage.append(box);
    const pin = el("div", "pin");
    pin.dataset.testid = "annotate-pin";
    pin.dataset.n = String(p.n);
    pin.textContent = String(p.n);
    pin.style.left = `${p.rect.x}px`;
    pin.style.top = `${p.rect.y}px`;
    pin.style.pointerEvents = "auto";
    pin.style.cursor = "pointer";
    pin.addEventListener("click", (e) => {
      e.stopPropagation();
      draft = { kind: "element", hit: { rect: p.rect, tag: p.tag ?? "", selector: p.selector ?? "" }, n: p.n, comment: p.comment ?? "", editing: true };
      render();
    });
    stage.append(pin);
  }
  // 评论框打开时仍画出当前元素的高亮，方便对照着写修改意见。
  const mark = draft ? { rect: draft.hit.rect, tag: draft.hit.tag, selector: draft.hit.selector } : hover;
  if (mark && !drag) {
    const box = el("div", "box");
    box.dataset.testid = "annotate-hover";
    place(box, mark.rect);
    stage.append(box);
    const pill = el("div", "pill");
    pill.dataset.testid = "annotate-pill";
    pill.textContent = `${mark.tag}  ${mark.selector}`;
    pill.style.left = `${Math.max(4, mark.rect.x)}px`;
    pill.style.top = `${Math.max(4, mark.rect.y - 20)}px`;
    stage.append(pill);
  }
  if (drag) {
    const box = el("div", "drag");
    const r = norm(drag);
    place(box, r);
    stage.append(box);
  }
  if (draft) {
    const pop = el("div", "pop");
    pop.dataset.testid = "annotate-popover";
    const pos = popPos(draft.hit.rect);
    pop.style.left = `${pos.x}px`;
    pop.style.top = `${pos.y}px`;
    const ta = document.createElement("textarea");
    ta.dataset.testid = "annotate-comment";
    ta.value = draft.comment;
    ta.placeholder = "写下要改什么…";
    pop.append(ta);
    const row = el("div", "row");
    if (draft.editing) {
      const del = document.createElement("button");
      del.className = "danger";
      del.dataset.testid = "annotate-delete";
      del.textContent = "删除";
      del.onclick = () => api.send({ kind: "delete", n: draft!.n });
      row.append(del);
    }
    const cancel = document.createElement("button");
    cancel.className = "ghost";
    cancel.dataset.testid = "annotate-cancel";
    cancel.textContent = "取消";
    cancel.onclick = () => api.send({ kind: "cancel" });
    const save = document.createElement("button");
    save.className = "save";
    save.dataset.testid = "annotate-save";
    save.textContent = "保存";
    save.onclick = () => api.send({ kind: "save", n: draft!.n, comment: ta.value, editing: !!draft!.editing });
    row.append(cancel, save);
    pop.append(row);
    stage.append(pop);
    ta.focus();
  }
}

function norm(d: { x: number; y: number; x2: number; y2: number }): Rect {
  const x = Math.min(d.x, d.x2);
  const y = Math.min(d.y, d.y2);
  return { x, y, w: Math.abs(d.x2 - d.x), h: Math.abs(d.y2 - d.y) };
}

stage.addEventListener("mousemove", (e) => {
  if (draft) return;
  if (down) {
    drag = { x: down.x, y: down.y, x2: e.clientX, y2: e.clientY };
    render();
    return;
  }
  api.send({ kind: "hover", x: e.clientX, y: e.clientY });
});
stage.addEventListener("mousedown", (e) => {
  if (draft || e.button !== 0) return;
  down = { x: e.clientX, y: e.clientY };
});
stage.addEventListener("mouseup", (e) => {
  if (!down) return;
  const start = down;
  down = null;
  const moved = Math.hypot(e.clientX - start.x, e.clientY - start.y) > 6;
  if (moved) {
    const r = norm({ x: start.x, y: start.y, x2: e.clientX, y2: e.clientY });
    drag = null;
    api.send({ kind: "region", ...r });
  } else {
    drag = null;
    api.send({ kind: "click", x: e.clientX, y: e.clientY });
  }
});
stage.addEventListener("wheel", (e) => {
  api.send({ kind: "wheel", x: e.clientX, y: e.clientY, dx: e.deltaX, dy: e.deltaY });
}, { passive: true });
stage.addEventListener("mouseleave", () => {
  if (!down) api.send({ kind: "hover-end" });
});

api.onState((raw) => {
  const s = raw as { pins?: Pin[]; hover?: Hover; draft?: Draft | null };
  pins = Array.isArray(s.pins) ? s.pins : [];
  hover = s.hover ?? null;
  draft = s.draft ?? null;
  render();
});

api.send({ kind: "ready" });

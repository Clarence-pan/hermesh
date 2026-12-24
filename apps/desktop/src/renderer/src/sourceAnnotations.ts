/** 源码行号标注：路径、快照截断，以及发给 Agent 的版本化记录。 */

export const SOURCE_LINE_MAX = 240;
export const SOURCE_COMMENT_MAX = 2000;
export const SOURCE_ANNOT_COLLAPSE = 3;

export type SourceAnnotPart = {
  id: string;
  path: string;
  line: number;
  text: string;
  comment: string;
};

export type SourceAnnotRecord = {
  annotations: Array<{
    n: number;
    path: string;
    line: number;
    ref: string;
    text: string;
    comment: string;
  }>;
};

const prefix =
  "[Source annotations v1] Line text is a snapshot from click time. Cite as @path:line. Paths are relative to the session folder when possible.\n";

const absPath = (p: string) => /^(\/|[A-Za-z]:[\\/]|~\/)/.test(p);

/** 相对项目根；已是相对路径则原样返回；根外文件保留原路径。 */
export function relativeSourcePath(path: string, folder = ""): string {
  const raw = path.replace(/\\/g, "/");
  const root = folder.replace(/\\/g, "/").replace(/\/+$/, "");
  if (root && (raw === root || raw.startsWith(root + "/"))) {
    const rel = raw === root ? "." : raw.slice(root.length + 1);
    return rel || raw;
  }
  if (!absPath(raw)) return raw.replace(/^\.\//, "");
  return path;
}

/** 保留点击时的行文本；过长则截断，避免撑爆消息。 */
export function snapshotLine(text: string, max = SOURCE_LINE_MAX): string {
  const line = text.replace(/\r$/, "");
  return line.length <= max ? line : line.slice(0, max) + "…";
}

export function clipComment(text: string, max = SOURCE_COMMENT_MAX): string {
  return text.length <= max ? text : text.slice(0, max);
}

export function sourceRef(path: string, line: number): string {
  return `@${path}:${line}`;
}

export function withSourceAnnotations(text: string, parts: SourceAnnotPart[]): string {
  if (!parts.length) return text;
  const annotations = parts.map((p, i) => ({
    n: i + 1,
    path: p.path,
    line: p.line,
    ref: sourceRef(p.path, p.line),
    text: p.text,
    comment: p.comment,
  }));
  const record: SourceAnnotRecord = { annotations };
  return [text, prefix + JSON.stringify(record)].filter(Boolean).join("\n\n");
}

export function splitSourceAnnotations(text: string): { text: string; record?: SourceAnnotRecord } {
  const i = text.lastIndexOf(prefix);
  if (i >= 0 && (!i || text[i - 1] === "\n")) {
    try {
      const record = JSON.parse(text.slice(i + prefix.length)) as SourceAnnotRecord;
      if (validRecord(record)) return { text: text.slice(0, i).trimEnd(), record };
    } catch {
      /* 残缺记录保持原文可见 */
    }
  }
  return { text };
}

function positive(n: number) {
  return Number.isSafeInteger(n) && n > 0;
}

function validRecord(r: SourceAnnotRecord) {
  return r && Array.isArray(r.annotations) && r.annotations.length > 0 && r.annotations.every(validAnn);
}

function validAnn(a: SourceAnnotRecord["annotations"][number]) {
  return (
    a &&
    positive(a.n) &&
    typeof a.path === "string" &&
    a.path.length > 0 &&
    positive(a.line) &&
    typeof a.ref === "string" &&
    typeof a.text === "string" &&
    typeof a.comment === "string"
  );
}

/** 同一文件同一行再次点击时聚焦已有标注，不重复添加。 */
export function addOrFocusAnnotation(
  list: SourceAnnotPart[],
  next: Omit<SourceAnnotPart, "id" | "comment"> & { comment?: string },
  id: string,
): { list: SourceAnnotPart[]; id: string; created: boolean } {
  const at = list.findIndex((x) => x.path === next.path && x.line === next.line);
  if (at >= 0) return { list, id: list[at]!.id, created: false };
  const part: SourceAnnotPart = {
    id,
    path: next.path,
    line: next.line,
    text: snapshotLine(next.text),
    comment: clipComment(next.comment ?? ""),
  };
  return { list: [...list, part], id, created: true };
}

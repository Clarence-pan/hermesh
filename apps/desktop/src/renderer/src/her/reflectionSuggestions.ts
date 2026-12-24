/** 从反思报告里拆出「建议」条目，保留每条内部的多行 Markdown。 */

const SUGGESTION_HEADING = /suggestion|建议|改善|Vorschlag|제안/i;
// 只把顶格列表项当成新建议；缩进的嵌套列表留在当前条目里。
const TOP_ITEM = /^(?:\d+\.|[-*+])\s+/;
const SUBHEAD = /^###\s+/;
const FENCE = /^(?: {0,3})(?:```|~~~)/;

function undentContinuation(line: string): string {
  // 列表续行通常缩进 2–4 空格；拆成独立条目后去掉这一层，代码块和嵌套列表才能再被 Markdown 认出来。
  return line.replace(/^(?: {1,4}|\t)/, "");
}

function isFence(line: string): boolean {
  return FENCE.test(line);
}

/** 找到建议章节，按顶层列表项或 ### 标题切开，条目正文保持多行 Markdown。 */
export function splitSuggestions(md: string): string[] {
  const blocks = md.split(/\n(?=## )/);
  const hit = blocks.find((b) => SUGGESTION_HEADING.test(b.split("\n")[0] ?? ""));
  if (!hit) return [];
  const lines = hit.split("\n").slice(1);
  const items: string[] = [];
  let cur: string[] = [];
  let fence = false;

  const flush = () => {
    const text = cur.join("\n").replace(/^\n+/, "").replace(/\n+$/, "");
    if (text) items.push(text);
    cur = [];
  };

  for (const line of lines) {
    if (isFence(line)) fence = !fence;
    if (!fence && (TOP_ITEM.test(line) || SUBHEAD.test(line))) {
      flush();
      cur.push(line.replace(TOP_ITEM, "").replace(SUBHEAD, ""));
      continue;
    }
    if (cur.length === 0) continue;
    cur.push(fence || line.trim() === "" ? line.replace(/^(?: {1,4}|\t)/, "") : undentContinuation(line));
  }
  flush();
  return items;
}

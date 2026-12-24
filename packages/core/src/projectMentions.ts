/** `@` 引用项目：按 machineId + projectId 定位，同名项目不会串到别的环境。 */

import { fuzzyMatch } from "./skills";

export type ProjectRef = {
  machineId: string;
  machineName: string;
  projectId: string;
  description?: string;
};

export type ProjectMentionHit = {
  start: number;
  query: string;
};

const TOKEN = /(^|[\s])@([^\s@]+)/g;

function machineToken(p: ProjectRef, projects: readonly ProjectRef[]): string {
  const name = p.machineName.trim();
  const nameTaken = projects.some((o) => o.machineId !== p.machineId && o.machineName.trim().toLowerCase() === name.toLowerCase());
  if (name && !/\s/.test(name) && !name.includes("/") && !nameTaken) return name;
  return p.machineId;
}

/** 同名项目是否出现在不止一台机器上。 */
export function projectNameShared(projects: readonly ProjectRef[], projectId: string): boolean {
  const machines = new Set<string>();
  for (const p of projects) {
    if (p.projectId === projectId) machines.add(p.machineId);
  }
  return machines.size > 1;
}

/** 选择器写入输入框的引用：名字唯一用 `@foo`，重名用 `@机器/foo`。 */
export function projectMention(p: ProjectRef, projects: readonly ProjectRef[]): string {
  if (!projectNameShared(projects, p.projectId)) return `@${p.projectId}`;
  return `@${machineToken(p, projects)}/${p.projectId}`;
}

/** 选择器和已发送消息上展示的标签，重名时带上环境名。 */
export function projectMentionLabel(p: ProjectRef, projects: readonly ProjectRef[]): string {
  if (!projectNameShared(projects, p.projectId)) return p.projectId;
  const env = p.machineName.trim() || p.machineId;
  return `${p.projectId} · ${env}`;
}

export function projectRefsOf(
  projects: readonly { machineId: string; projectId: string; description?: string }[],
  machines: readonly { machineId: string; machineName?: string }[],
): ProjectRef[] {
  const names = new Map(machines.map((m) => [m.machineId, m.machineName || m.machineId]));
  return projects
    .filter((p) => p.machineId && p.projectId)
    .map((p) => ({
      machineId: p.machineId,
      machineName: names.get(p.machineId) || p.machineId,
      projectId: p.projectId,
      description: p.description,
    }));
}

/** 光标前若是 `@` 或 `@query`（`@` 在开头或空白之后），取出过滤词。 */
export function projectQuery(text: string, caret = text.length): ProjectMentionHit | null {
  const at = Math.max(0, Math.min(caret, text.length));
  let i = at;
  while (i > 0 && !/\s/.test(text[i - 1]!) && text[i - 1] !== "@") i -= 1;
  if (i === 0 || text[i - 1] !== "@") return null;
  const start = i - 1;
  if (start > 0 && !/\s/.test(text[start - 1]!)) return null;
  return { start, query: text.slice(i, at) };
}

export function filterProjectMentions(projects: readonly ProjectRef[], query: string): ProjectRef[] {
  const q = query.toLowerCase().trim();
  return projects.filter((p) => {
    if (!q) return true;
    const mention = projectMention(p, projects).slice(1);
    return (
      fuzzyMatch(p.projectId, query) ||
      fuzzyMatch(p.machineName, query) ||
      fuzzyMatch(p.machineId, query) ||
      fuzzyMatch(mention, query) ||
      (p.description ?? "").toLowerCase().includes(q)
    );
  });
}

/** 把 `[start, caret)` 换成项目引用，光标落到引用后的空格。 */
export function insertProjectMention(text: string, start: number, caret: number, mention: string): { text: string; caret: number } {
  const from = Math.max(0, Math.min(start, text.length));
  const to = Math.max(from, Math.min(caret, text.length));
  const token = mention.endsWith(" ") ? mention : `${mention} `;
  return { text: text.slice(0, from) + token + text.slice(to), caret: from + token.length };
}

function findMachine(projects: readonly ProjectRef[], key: string): string | null {
  const want = key.toLowerCase();
  const byId = projects.find((p) => p.machineId.toLowerCase() === want);
  if (byId) return byId.machineId;
  const named = [...new Set(projects.filter((p) => p.machineName.toLowerCase() === want).map((p) => p.machineId))];
  return named.length === 1 ? named[0]! : null;
}

function resolveToken(token: string, projects: readonly ProjectRef[]): ProjectRef | null {
  const slash = token.indexOf("/");
  if (slash > 0 && slash < token.length - 1) {
    const machineId = findMachine(projects, token.slice(0, slash));
    if (!machineId) return null;
    const projectId = token.slice(slash + 1);
    const hits = projects.filter((p) => p.machineId === machineId && p.projectId === projectId);
    return hits.length === 1 ? hits[0]! : null;
  }
  const hits = projects.filter((p) => p.projectId === token);
  // 重名时绝不按名字展开成全部环境。
  return hits.length === 1 ? hits[0]! : null;
}

/** 从正文解析出被引用的项目；每个 token 最多对应一个 machine+project。 */
export function resolveProjectMentions(text: string, projects: readonly ProjectRef[]): ProjectRef[] {
  const out: ProjectRef[] = [];
  const seen = new Set<string>();
  for (const m of text.matchAll(TOKEN)) {
    const hit = resolveToken(m[2]!, projects);
    if (!hit) continue;
    const key = `${hit.machineId}\0${hit.projectId}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(hit);
  }
  return out;
}

/** 已发送消息：重名引用改写成「项目 · 环境」，方便看出选的是哪一台。 */
export function displayProjectMentions(text: string, projects: readonly ProjectRef[]): string {
  return text.replace(TOKEN, (all, lead: string, token: string) => {
    const hit = resolveToken(token, projects);
    if (!hit || !projectNameShared(projects, hit.projectId)) return all;
    return `${lead}@${projectMentionLabel(hit, projects)}`;
  });
}

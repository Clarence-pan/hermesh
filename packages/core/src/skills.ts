/** 输入框里引用一条 skill 时插入的文本，以及 `/` 提示的过滤。 */

export type SkillHint = {
  name: string;
  description: string;
  source?: string;
  path?: string;
};

export type SlashHint = {
  label: string;
  desc: string;
  kind: "builtin" | "command" | "skill";
  mention: string;
  source?: string;
};

/** Her、Pi 与 OMP 用 `/skill:name`，Codex 用 `$name`，其余 coding agent 用 `/name`。 */
export function skillMention(agent: string, name: string): string {
  if (agent === "her" || agent === "pi" || agent === "omp") return `/skill:${name}`;
  if (agent === "codex") return `$${name}`;
  return `/${name}`;
}

export function skillAgentKey(inst: { instanceId?: string; driver?: string; acpFlavor?: string } | undefined): string {
  if (!inst) return "";
  if (inst.driver === "her" || inst.instanceId === "her") return "her";
  if (inst.driver === "acp" && inst.acpFlavor) return inst.acpFlavor;
  return inst.driver || inst.instanceId || "";
}

/** 名称或描述的子序列模糊匹配，大小写不敏感。 */
export function fuzzyMatch(text: string, query: string): boolean {
  const t = text.toLowerCase();
  const q = query.toLowerCase().trim();
  if (!q) return true;
  if (t.includes(q)) return true;
  let i = 0;
  for (const ch of t) {
    if (ch === q[i]) i += 1;
    if (i === q.length) return true;
  }
  return false;
}

export function filterSkills(skills: readonly SkillHint[], query: string): SkillHint[] {
  return skills.filter((s) => fuzzyMatch(s.name, query) || s.description.toLowerCase().includes(query.toLowerCase().trim()));
}

/** 输入以 `/` 开头且尚未出现空格时，取出过滤词；否则不是 slash 提示。 */
export function slashQuery(text: string): string | null {
  if (!text.startsWith("/") || /\s/.test(text)) return null;
  return text.slice(1);
}

export function filterSlashHints(hints: readonly SlashHint[], query: string): SlashHint[] {
  const q = query.toLowerCase().trim();
  return hints.filter((h) => fuzzyMatch(h.label, query) || fuzzyMatch(h.mention, query) || h.desc.toLowerCase().includes(q));
}

/** 把选中的引用写进输入框：替换开头的 `/query`，否则追加到末尾。 */
export function insertMention(text: string, mention: string): string {
  const token = mention.endsWith(" ") ? mention : `${mention} `;
  if (slashQuery(text) !== null) return token;
  const trimmed = text.replace(/\s+$/, "");
  return trimmed ? `${trimmed} ${token}` : token;
}

const CACHE_TTL_MS = 30_000;
const skillCache = new Map<string, { at: number; skills: SkillHint[] }>();

export function skillCacheKey(machineId: string, projectId: string, agent: string): string {
  return `${machineId}\0${projectId}\0${agent}`;
}

export function readSkillCache(key: string, now = Date.now()): SkillHint[] | undefined {
  const hit = skillCache.get(key);
  if (!hit || now - hit.at >= CACHE_TTL_MS) return undefined;
  return hit.skills;
}

export function writeSkillCache(key: string, skills: SkillHint[], now = Date.now()): void {
  skillCache.set(key, { at: now, skills });
}

export function clearSkillCache(): void {
  skillCache.clear();
}

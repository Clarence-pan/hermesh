import type { ModelFallbacks, ThinkingLevel } from "@hermesh/her-protocol";

/** 连续失败这么多次就换下一个模型。界面最多调到 20，服务端再夹到 100。 */
export const DEFAULT_THRESHOLD = 3;
/** 被换下的模型默认冷却一小时，然后因为它更靠前，下次调用会再试它。 */
export const DEFAULT_COOLDOWN_SECS = 3600;
export const MAX_FALLBACKS = 8;
export const MAX_COOLDOWN_MINUTES = 7 * 24 * 60;

export type FallbackDraft = { model: string; thinking: ThinkingLevel };

export type FallbackPolicy = {
  models: FallbackDraft[];
  threshold: number;
  cooldownSecs: number;
};

/** `provider/model` 里第一个斜杠之前是服务商。没有斜杠时整段都算。 */
export function modelProvider(id: string): string {
  const i = id.indexOf("/");
  return (i <= 0 ? id : id.slice(0, i)).trim();
}

/** 和主模型或其他降级项用了同一个服务商。只提示，不阻止保存。 */
export function sharesProvider(model: string, others: string[]): boolean {
  const provider = modelProvider(model);
  if (!provider || !model.trim()) return false;
  return others.some((other) => other.trim() && modelProvider(other) === provider);
}

export function policyFrom(fallbacks: ModelFallbacks | null | undefined): FallbackPolicy {
  return {
    models: (fallbacks?.models ?? []).map((m) => ({ model: m.model, thinking: m.thinking })),
    threshold: fallbacks?.threshold ?? DEFAULT_THRESHOLD,
    cooldownSecs: fallbacks?.cooldown_secs ?? DEFAULT_COOLDOWN_SECS,
  };
}

/** 拖到第 to 位。顺序就是故障时的尝试顺序。 */
export function moveItem<T>(items: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= items.length || to >= items.length) return items;
  const next = items.slice();
  const [moved] = next.splice(from, 1);
  next.splice(to, 0, moved);
  return next;
}

/** 新的降级项优先选一个还没出现、而且服务商不同的模型。 */
export function nextFallbackModel(primary: string, existing: string[], catalog: { id: string; provider: string }[]): string | null {
  const used = new Set([primary, ...existing].filter(Boolean));
  const primaryProvider = modelProvider(primary);
  const free = catalog.filter((m) => m.id && !used.has(m.id));
  const other = free.find((m) => m.provider !== primaryProvider) ?? free[0];
  return other?.id ?? catalog.find((m) => m.id === primary)?.id ?? null;
}

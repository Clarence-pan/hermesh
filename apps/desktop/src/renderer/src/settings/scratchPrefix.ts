/** 临时工作区前缀：空字符串表示恢复默认。 */
export const defaultScratchPrefix = "~/.her/workspace";

export function displayScratchPrefix(prefix: string | undefined): string {
  const trimmed = (prefix ?? "").trim();
  return trimmed || defaultScratchPrefix;
}

export function scratchPrefixToSave(input: string): string {
  return input.trim();
}

/** `/` 提示打开时，方向键、回车、Esc 由列表处理，避免误发送。 */
export function skillSuggestKeys(
  e: { key: string; shiftKey: boolean; metaKey: boolean; ctrlKey: boolean; altKey: boolean; preventDefault: () => void },
  open: boolean,
  count: number,
  active: number,
  setActive: (i: number) => void,
  pick: () => void,
  close: () => void,
): boolean {
  if (!open || count === 0) return false;
  if (e.key === "ArrowDown") {
    e.preventDefault();
    setActive((active + 1) % count);
    return true;
  }
  if (e.key === "ArrowUp") {
    e.preventDefault();
    setActive(active <= 0 ? count - 1 : active - 1);
    return true;
  }
  if (e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
    e.preventDefault();
    pick();
    return true;
  }
  if (e.key === "Escape") {
    e.preventDefault();
    close();
    return true;
  }
  if (e.key === "Tab") {
    e.preventDefault();
    pick();
    return true;
  }
  return false;
}

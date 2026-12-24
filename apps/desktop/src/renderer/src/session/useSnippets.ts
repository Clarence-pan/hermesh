import { useEffect, useState } from "react";
import { readSnippets, SNIPPETS_EVENT, type Snippet } from "./snippetMemory";

/** 设置页改过常用语后，输入框立刻读到新列表。 */
export function useSnippets(): Snippet[] {
  const [list, setList] = useState(readSnippets);
  useEffect(() => {
    const sync = () => setList(readSnippets());
    window.addEventListener(SNIPPETS_EVENT, sync);
    window.addEventListener("storage", sync);
    return () => {
      window.removeEventListener(SNIPPETS_EVENT, sync);
      window.removeEventListener("storage", sync);
    };
  }, []);
  return list;
}

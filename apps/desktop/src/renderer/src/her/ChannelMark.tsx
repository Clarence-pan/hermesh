import type { ChannelKind } from "./channels";

// A chat channel's mark, as the prototype draws it (docs/her-channels-demo.html): its colour and letter. It stands
// for Her's avatar on a channel place's conversation in the session list.

const marks: Record<ChannelKind, [string, string]> = { feishu: ["#3370ff", "飞"], lark: ["#00b3a1", "L"], telegram: ["#2aabee", "T"], weixin: ["#07c160", "微"] };

/** A channel's mark: its colour and letter. */
export function ChannelMark({ kind, size = 26 }: { kind: string; size?: number }) {
  const [bg, letter] = marks[kind as ChannelKind] ?? ["var(--fill2)", "?"];
  return (
    <span className="ch-mark" style={{ background: bg, width: size, height: size, fontSize: Math.round(size * 0.46), borderRadius: Math.round(size * 0.27) }} aria-hidden="true">
      {letter}
    </span>
  );
}

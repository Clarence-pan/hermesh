import { Code, ConnectError } from "@connectrpc/connect";
import type { Machine } from "@hermesh/proto/local";

// A machine whose Hermesh is older than this app (docs/version-skew.md).

/**
 * The error says the machine's Hermesh is older than this app (§6.3): her lacks the method, or
 * hermeshd or its services don't know the call.
 */
export function needsUpdate(e: unknown): boolean {
  if (e instanceof ConnectError) return e.code === Code.Unimplemented;
  return (e as { kind?: unknown } | null)?.kind === "method_not_found";
}

/**
 * her 进程比这个客户端旧：`session/op` 的 Op 枚举里没有客户端发来的变体，serde 原样报错。
 * 方法列表里仍有 `session/op`，所以这和「机器没有这个方法」不是同一件事。重启后的 her 才认识新操作。
 */
export function herBinaryTooOld(e: unknown): boolean {
  const raw = e instanceof Error ? e.message : typeof e === "string" ? e : (e as { message?: unknown } | null)?.message;
  return typeof raw === "string" && /unknown variant `[^`]+`, expected one of `prompt`/.test(raw);
}

/** 这条提示对应的协议能力。旧构建不认识它。 */
export const HER_CAPABILITY = "set_fallbacks";

// 桌面构建时由 electron-vite 注入。测试和未注入的环境里这个标识不存在。
declare const __HERMESH_COMMIT__: string | undefined;

let notedHerRaw = "";

/** 记住这台机器上正在跑的 her 报上来的版本串（语义化版本，或 `版本+提交`）。提示文案读这里。 */
export function noteHerBuild(raw: string | undefined | null) {
  notedHerRaw = (raw ?? "").trim();
}

export function notedHerBuild(): string {
  return notedHerRaw;
}

/** 从 `0.2.0+abc` 拆出版本和提交。没有 `+` 是旧 her：只有版本，提交未知。 */
export function splitHerBuild(raw: string | undefined | null): { version: string; commit: string } {
  const text = (raw ?? "").trim();
  const plus = text.indexOf("+");
  if (!text) return { version: "", commit: "" };
  if (plus < 0) return { version: text, commit: "" };
  return { version: text.slice(0, plus), commit: text.slice(plus + 1) };
}

export function desktopCommit(): string {
  try {
    return typeof __HERMESH_COMMIT__ === "string" ? __HERMESH_COMMIT__.trim() : "";
  } catch {
    return "";
  }
}

/** 提示和设置页脚要用的几段。空的版本/提交留给文案填「未知」；没有应用提交号时用破折号，不说它早于某项能力。 */
export function describeHerBuild(raw: string | undefined | null, appVersion: string, appCommit: string) {
  const build = splitHerBuild(raw);
  const commit = appCommit.trim();
  return {
    version: build.version,
    commit: build.commit,
    app: appVersion.trim(),
    appCommit: commit || "—",
    needs: HER_CAPABILITY,
    since: HER_CAPABILITY,
  };
}

/**
 * Whether the owner's devices can call `method` of her's protocol on this machine (§6.1): undefined
 * while unknown (her not running there, or a machine too old to list its methods), which callers
 * take as yes.
 */
export function herAnswers(m: Machine, method: string): boolean | undefined {
  const methods = m.her?.methods ?? [];
  return methods.length ? methods.includes(method) : undefined;
}

/**
 * Whether hermeshd on this machine answers `method` of its MachineAdminService
 * (MachineStatus.methods, docs/settings-environments.md §5.7.6): undefined for a machine
 * from before the list, which callers take as yes and the safety net catches.
 */
export function machineAnswers(m: Machine, method: string): boolean | undefined {
  const methods = m.status?.methods ?? [];
  return methods.length ? methods.includes(method) : undefined;
}

/**
 * Older hermeshd versions rejected archiving a session with `workspace kept: … (!! path)`.
 * Returns `{ path }` when matched (path is "" when none was named), or undefined otherwise.
 */
export function workspaceKeptError(raw: string): { path: string } | undefined {
  if (!raw.startsWith("workspace kept:")) return undefined;
  const m = raw.match(/\((?:!!\s+|\?\?\s+)?([^()]+)\)\s*$/);
  return { path: m?.[1]?.trim() ?? "" };
}

/**
 * Maps hermeshd's signing errors (internal/owner/signing.go) to their localized key under
 * `common:signing.*`, or undefined when `e` is not a signing failure.
 */
export function signingErrorKey(e: unknown): "declined" | "unavailable" | "timedOut" | "keyTimedOut" | undefined {
  const raw = e instanceof ConnectError ? e.rawMessage : e instanceof Error ? e.message : String(e);
  if (raw.includes("the owner declined to sign")) return "declined";
  if (raw.includes("the signer exited unexpectedly before confirming")) return "unavailable";
  if (raw.includes("timed out waiting for the owner to confirm")) return "timedOut";
  if (raw.includes("timed out waiting for the signer to create a root key")) return "keyTimedOut";
  return undefined;
}

/**
 * Maps hermeshd's and the center's refusals of an invite link (internal/owner/shares.go,
 * pkg/relay/shares.go) to their localized key under `share:accept.*`, or undefined for any other error.
 */
export function inviteErrorKey(e: unknown): "ownLink" | "otherServer" | "badLink" | undefined {
  const raw = e instanceof ConnectError ? e.rawMessage : e instanceof Error ? e.message : String(e);
  if (raw.startsWith("this is your own link")) return "ownLink";
  if (raw.startsWith("this link is from another server")) return "otherServer";
  if (raw === "not a share link") return "badLink";
  return undefined;
}

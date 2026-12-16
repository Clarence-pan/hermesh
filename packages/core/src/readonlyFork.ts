import { InteractionMode } from "@hermesh/proto/session";

/**
 * First turn of a read-only side conversation. English on purpose: it is an
 * instruction to the coding agent, not a label in the owner's language.
 * iOS and Android send the same text.
 */
export const readOnlyForkPrompt =
  "This is a read-only fork of the current conversation. Do not execute or continue the original task. Do not modify files, and do not run commands that change the workspace, git state, or any external system. You may only do read-only review, analysis, and answer questions.";

/**
 * Plan mode is the existing read-only/plan switch (ACP session/set_mode, Claude plan, Codex read-only).
 * QwenPaw rejects it in the kernel, so that agent stays on its current mode and follows the prompt only.
 */
export function readOnlyForkInteractionMode(driver: string, acpFlavor: string, instanceId: string): InteractionMode | undefined {
  const flavor = (acpFlavor || instanceId).toLowerCase();
  if (driver === "acp" && flavor === "qwenpaw") return undefined;
  return InteractionMode.PLAN;
}

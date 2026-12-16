import { describe, expect, it } from "vitest";
import { InteractionMode } from "@hermesh/proto/session";
import { readOnlyForkInteractionMode, readOnlyForkPrompt } from "./readonlyFork";

describe("readOnlyFork", () => {
  it("tells the agent the fork is read-only", () => {
    expect(readOnlyForkPrompt).toMatch(/read-only fork/i);
    expect(readOnlyForkPrompt).toMatch(/Do not execute or continue the original task/);
    expect(readOnlyForkPrompt).toMatch(/Do not modify files/);
    expect(readOnlyForkPrompt).toMatch(/read-only review, analysis, and answer questions/);
  });

  it("uses plan mode except for QwenPaw, which does not advertise it", () => {
    expect(readOnlyForkInteractionMode("acp", "claude", "claude")).toBe(InteractionMode.PLAN);
    expect(readOnlyForkInteractionMode("claude", "", "claude")).toBe(InteractionMode.PLAN);
    expect(readOnlyForkInteractionMode("codex", "", "codex")).toBe(InteractionMode.PLAN);
    expect(readOnlyForkInteractionMode("acp", "", "pi")).toBe(InteractionMode.PLAN);
    expect(readOnlyForkInteractionMode("acp", "qwenpaw", "qwenpaw")).toBeUndefined();
    expect(readOnlyForkInteractionMode("acp", "", "qwenpaw")).toBeUndefined();
  });
});

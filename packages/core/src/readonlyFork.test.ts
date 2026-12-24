import { describe, expect, it } from "vitest";
import { InteractionMode } from "@hermesh/proto/session";
import { progressSummaryMessage, progressSummaryPrompt, readOnlyFirstMessage, readOnlyForkInteractionMode, readOnlyForkPrompt } from "./readonlyFork";

describe("readOnlyFork", () => {
  it("tells the agent the fork is read-only", () => {
    expect(readOnlyForkPrompt).toMatch(/read-only fork/i);
    expect(readOnlyForkPrompt).toMatch(/Do not execute or continue the original task/);
    expect(readOnlyForkPrompt).toMatch(/Do not modify files/);
    expect(readOnlyForkPrompt).toMatch(/read-only review, analysis, and answer questions/);
  });

  it("holds the read-only prompt until the first user message", () => {
    expect(readOnlyFirstMessage("what changed?")).toBe(`${readOnlyForkPrompt}\n\nwhat changed?`);
    expect(readOnlyFirstMessage("  ")).toBe(readOnlyForkPrompt);
  });

  it("asks for a progress summary without continuing the original task", () => {
    expect(progressSummaryPrompt).toMatch(/summarize the current progress/i);
    expect(progressSummaryPrompt).toMatch(/Do not continue the original task/);
    expect(progressSummaryMessage()).toBe(`${readOnlyForkPrompt}\n\n${progressSummaryPrompt}`);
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

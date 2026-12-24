import { describe, expect, it, beforeEach } from "vitest";
import {
  clearSkillCache,
  filterSkills,
  filterSlashHints,
  fuzzyMatch,
  insertMention,
  readSkillCache,
  skillAgentKey,
  skillCacheKey,
  skillMention,
  slashQuery,
  writeSkillCache,
} from "./skills";

describe("skillMention", () => {
  it("uses each agent's own invocation syntax", () => {
    expect(skillMention("her", "weekly")).toBe("/skill:weekly");
    expect(skillMention("pi", "review")).toBe("/skill:review");
    expect(skillMention("codex", "lint")).toBe("$lint");
    expect(skillMention("claude", "notes")).toBe("/notes");
    expect(skillMention("omp", "ship")).toBe("/skill:ship");
  });
});

describe("skillAgentKey", () => {
  it("prefers her, then ACP flavor, then driver", () => {
    expect(skillAgentKey({ instanceId: "her", driver: "her" })).toBe("her");
    expect(skillAgentKey({ instanceId: "omp", driver: "acp", acpFlavor: "omp" })).toBe("omp");
    expect(skillAgentKey({ instanceId: "claude", driver: "claude" })).toBe("claude");
  });
});

describe("fuzzyMatch", () => {
  it("matches substrings and subsequences", () => {
    expect(fuzzyMatch("weekly-report", "wkr")).toBe(true);
    expect(fuzzyMatch("Write the weekly report", "report")).toBe(true);
    expect(fuzzyMatch("deploy", "xyz")).toBe(false);
  });
});

describe("slashQuery", () => {
  it("opens only for a leading slash without spaces", () => {
    expect(slashQuery("/")).toBe("");
    expect(slashQuery("/rev")).toBe("rev");
    expect(slashQuery("/review now")).toBeNull();
    expect(slashQuery("see /review")).toBeNull();
  });
});

describe("filterSkills", () => {
  it("filters by name or description", () => {
    const skills = [
      { name: "review", description: "Check the diff" },
      { name: "deploy", description: "Ship to staging" },
    ];
    expect(filterSkills(skills, "stag").map((s) => s.name)).toEqual(["deploy"]);
    expect(filterSkills(skills, "rev").map((s) => s.name)).toEqual(["review"]);
    expect(filterSkills(skills, "diff").map((s) => s.name)).toEqual(["review"]);
  });
});

describe("insertMention", () => {
  it("replaces a slash query and otherwise appends", () => {
    expect(insertMention("/rev", "/review")).toBe("/review ");
    expect(insertMention("please", "/skill:weekly")).toBe("please /skill:weekly ");
    expect(insertMention("", "$lint")).toBe("$lint ");
  });
});

describe("filterSlashHints", () => {
  it("keeps slash commands beside skills", () => {
    const hints = [
      { label: "/rewind", desc: "Rewind", kind: "builtin" as const, mention: "/rewind" },
      { label: "/review", desc: "Workspace command", kind: "command" as const, mention: "/review" },
      { label: "lint", desc: "Project lint", kind: "skill" as const, mention: "$lint" },
    ];
    expect(filterSlashHints(hints, "re").map((h) => h.label)).toEqual(["/rewind", "/review"]);
    expect(filterSlashHints(hints, "li").map((h) => h.mention)).toEqual(["$lint"]);
  });
});

describe("skill cache", () => {
  beforeEach(() => clearSkillCache());
  it("returns a hit inside the TTL and misses after it", () => {
    const key = skillCacheKey("m1", "p1", "claude");
    writeSkillCache(key, [{ name: "review", description: "x" }], 1_000);
    expect(readSkillCache(key, 1_000)?.[0].name).toBe("review");
    expect(readSkillCache(key, 1_000 + 29_000)?.[0].name).toBe("review");
    expect(readSkillCache(key, 1_000 + 30_000)).toBeUndefined();
  });
});

import { describe, expect, it } from "vitest";
import {
  displayProjectMentions,
  filterProjectMentions,
  insertProjectMention,
  projectMention,
  projectMentionLabel,
  projectQuery,
  projectRefsOf,
  resolveProjectMentions,
  type ProjectRef,
} from "./projectMentions";

const envA: ProjectRef = { machineId: "mac-a", machineName: "Environment A", projectId: "foo" };
const envB: ProjectRef = { machineId: "mac-b", machineName: "Environment B", projectId: "foo" };
const unique: ProjectRef = { machineId: "mac-a", machineName: "Environment A", projectId: "bar" };
const all = [envA, envB, unique];

describe("projectQuery", () => {
  it("opens for @ at start or after space, not inside an email", () => {
    expect(projectQuery("@")).toEqual({ start: 0, query: "" });
    expect(projectQuery("@fo")).toEqual({ start: 0, query: "fo" });
    expect(projectQuery("see @Environment")).toEqual({ start: 4, query: "Environment" });
    expect(projectQuery("user@host")).toBeNull();
    expect(projectQuery("@foo now")).toBeNull();
  });
});

describe("same-named projects across environments", () => {
  it("picker mention for Environment A is unique and does not name Environment B", () => {
    expect(projectMention(envA, all)).toBe("@mac-a/foo");
    expect(projectMention(envB, all)).toBe("@mac-b/foo");
    expect(projectMentionLabel(envA, all)).toBe("foo · Environment A");
    expect(projectMentionLabel(envB, all)).toBe("foo · Environment B");
  });

  it("selecting Environment A's foo only resolves that project", () => {
    const mention = projectMention(envA, all);
    const inserted = insertProjectMention("@", 0, 1, mention);
    expect(inserted.text).toBe("@mac-a/foo ");
    const resolved = resolveProjectMentions(inserted.text, all);
    expect(resolved).toEqual([envA]);
    expect(resolved.map((p) => p.machineId)).toEqual(["mac-a"]);
  });

  it("a bare @foo that matches two environments attaches neither", () => {
    expect(resolveProjectMentions("please check @foo", all)).toEqual([]);
  });

  it("sent text shows which environment was mentioned", () => {
    expect(displayProjectMentions("look at @mac-a/foo", all)).toBe("look at @foo · Environment A");
    expect(displayProjectMentions("look at @foo", all)).toBe("look at @foo");
  });
});

describe("unique project names", () => {
  it("keeps @bar and resolves the one project", () => {
    expect(projectMention(unique, all)).toBe("@bar");
    expect(resolveProjectMentions("ship @bar", all)).toEqual([unique]);
    expect(displayProjectMentions("ship @bar", all)).toBe("ship @bar");
  });
});

describe("filterProjectMentions", () => {
  it("lists each environment's project separately", () => {
    const hits = filterProjectMentions(all, "foo");
    expect(hits.map((p) => `${p.machineId}/${p.projectId}`)).toEqual(["mac-a/foo", "mac-b/foo"]);
  });
});

describe("projectRefsOf", () => {
  it("fills machine names from the machine list", () => {
    expect(projectRefsOf([{ machineId: "mac-a", projectId: "foo" }], [{ machineId: "mac-a", machineName: "Environment A" }])).toEqual([
      { machineId: "mac-a", machineName: "Environment A", projectId: "foo", description: undefined },
    ]);
  });
});

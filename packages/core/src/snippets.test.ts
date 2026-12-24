import { describe, expect, it } from "vitest";
import {
  cleanSnippet,
  expandSnippet,
  filterSnippets,
  insertSnippet,
  normalizeSlug,
  snippetPreview,
  snippetQuery,
  uniqueSnippets,
  validSlug,
} from "./snippets";

describe("normalizeSlug", () => {
  it("strips space and extra dollar prefixes", () => {
    expect(normalizeSlug("  $build  ")).toBe("build");
    expect(normalizeSlug("$$构建")).toBe("构建");
    expect(normalizeSlug("$ review")).toBe("review");
  });
});

describe("validSlug", () => {
  it("allows letters, digits, hyphen and underscore", () => {
    expect(validSlug("build")).toBe(true);
    expect(validSlug("构建")).toBe(true);
    expect(validSlug("code-review_2")).toBe(true);
    expect(validSlug("")).toBe(false);
    expect(validSlug("has space")).toBe(false);
    expect(validSlug("bad$slug")).toBe(false);
  });
});

describe("cleanSnippet", () => {
  it("keeps multiline content and rejects empty slug or body", () => {
    expect(cleanSnippet({ slug: " $build ", content: "line1\nline2" })).toEqual({ slug: "build", content: "line1\nline2" });
    expect(cleanSnippet({ slug: "", content: "x" })).toBeNull();
    expect(cleanSnippet({ slug: "ok", content: "" })).toBeNull();
  });
});

describe("uniqueSnippets", () => {
  it("keeps the last write of a slug", () => {
    expect(uniqueSnippets([
      { slug: "build", content: "old" },
      { slug: "$build", content: "new\nlines" },
      { slug: "构建", content: "中文" },
    ])).toEqual([
      { slug: "build", content: "new\nlines" },
      { slug: "构建", content: "中文" },
    ]);
  });
});

describe("snippetQuery", () => {
  it("opens for a dollar token at the caret", () => {
    expect(snippetQuery("$")).toEqual({ start: 0, query: "" });
    expect(snippetQuery("$bui")).toEqual({ start: 0, query: "bui" });
    expect(snippetQuery("please $构建")).toEqual({ start: 7, query: "构建" });
    expect(snippetQuery("a$b")).toBeNull();
    expect(snippetQuery("$build now")).toBeNull();
    expect(snippetQuery("see $re more", 7)).toEqual({ start: 4, query: "re" });
  });
});

describe("filterSnippets", () => {
  it("matches slug or content", () => {
    const list = [
      { slug: "build", content: "Run the release build" },
      { slug: "构建", content: "先编译再跑测试" },
    ];
    expect(filterSnippets(list, "rel").map((s) => s.slug)).toEqual(["build"]);
    expect(filterSnippets(list, "编译").map((s) => s.slug)).toEqual(["构建"]);
    expect(filterSnippets(list, "bld").map((s) => s.slug)).toEqual(["build"]);
    expect(filterSnippets(list, "").map((s) => s.slug)).toEqual(["build", "构建"]);
  });
});

describe("expandSnippet", () => {
  it("replaces the dollar token and keeps surrounding text", () => {
    expect(expandSnippet("please $bui", 7, 11, "Run tests\nthen ship")).toEqual({
      text: "please Run tests\nthen ship",
      caret: 26,
    });
  });
});

describe("insertSnippet", () => {
  it("inserts at the caret", () => {
    expect(insertSnippet("ab", 1, "X\nY")).toEqual({ text: "aX\nYb", caret: 4 });
  });
});

describe("snippetPreview", () => {
  it("flattens newlines for the list", () => {
    expect(snippetPreview("one\n\ntwo")).toBe("one two");
  });
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { splitSuggestions } from "./reflectionSuggestions.ts";

const REPORT = `# Her harness reflection

## Recurring patterns and friction

- tool failed twice

## Prioritized harness improvement suggestions

1. **Surface tool-failure clusters**

   Repeated \`bash\` failures should stop after two identical errors.

   - Keep the tool name, error, and session id
   - Do not retry the same command blindly

   \`\`\`
   When a tool fails twice with the same error, stop retrying.
   \`\`\`

   > Advice only. The owner decides what to land.

2. Reduce approval friction for [read-only tools](https://example.invalid/her).

   Ask less often for \`read\`.

## Copyable prompt snippets

\`\`\`
ignore this fence; it is not a suggestion
\`\`\`
`;

test("splitSuggestions keeps multi-line Markdown inside each suggestion", () => {
  const items = splitSuggestions(REPORT);
  assert.equal(items.length, 2);
  assert.match(items[0], /\*\*Surface tool-failure clusters\*\*/);
  assert.match(items[0], /Repeated `bash` failures/);
  assert.match(items[0], /^- Keep the tool name/m);
  assert.match(items[0], /^```$/m);
  assert.match(items[0], /stop retrying/);
  assert.match(items[0], /^> Advice only/m);
  assert.equal(items[0].includes("\n"), true);
  assert.match(items[1], /\[read-only tools\]\(https:\/\/example\.invalid\/her\)/);
  assert.match(items[1], /Ask less often/);
  assert.equal(items.some((item) => item.includes("ignore this fence")), false);
});

test("splitSuggestions does not collapse a suggestion to one plain line", () => {
  const items = splitSuggestions(REPORT);
  assert.ok(items[0].split("\n").length >= 6);
  assert.equal(items[0].startsWith("**Surface"), true);
});

test("fenced code inside a suggestion does not start a new item", () => {
  const md = `## Suggestions

1. Keep retries bounded

   \`\`\`
   1. this looks like a list but is code
   - also code
   \`\`\`

2. Next item
`;
  const items = splitSuggestions(md);
  assert.equal(items.length, 2);
  assert.match(items[0], /this looks like a list but is code/);
  assert.equal(items[1], "Next item");
});

test("preserved suggestion Markdown still parses as lists, fences, and quotes", async () => {
  const { unified } = await import("unified");
  const remarkParse = (await import("remark-parse")).default;
  const remarkGfm = (await import("remark-gfm")).default;
  const items = splitSuggestions(REPORT);
  const tree = unified().use(remarkParse).use(remarkGfm).parse(items[0]) as {
    children: Array<{ type: string }>;
  };
  const kinds = tree.children.map((n) => n.type);
  assert.ok(kinds.includes("paragraph"));
  assert.ok(kinds.includes("list"));
  assert.ok(kinds.includes("code"));
  assert.ok(kinds.includes("blockquote"));
});

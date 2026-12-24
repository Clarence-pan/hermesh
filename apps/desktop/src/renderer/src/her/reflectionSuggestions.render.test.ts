import assert from "node:assert/strict";
import { test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ReactMarkdown from "react-markdown";
import gfm from "remark-gfm";
import { splitSuggestions } from "./reflectionSuggestions.ts";

const REPORT = `## Prioritized harness improvement suggestions

1. **Surface tool-failure clusters**

   Repeated \`bash\` failures should stop after two identical errors.

   - Keep the tool name, error, and session id
   - Do not retry the same command blindly

   \`\`\`
   When a tool fails twice with the same error, stop retrying.
   \`\`\`

   > Advice only. The owner decides what to land.
`;

test("Suggestions view Markdown renders lists, code, quotes, and paragraphs", () => {
  const item = splitSuggestions(REPORT)[0];
  assert.ok(item.includes("\n"));
  // 建议条目保留多行 Markdown 后，按文档方式渲染出列表、代码块和引用。
  const html = renderToStaticMarkup(createElement(ReactMarkdown, { remarkPlugins: [gfm], children: item }));
  assert.match(html, /<strong>Surface tool-failure clusters<\/strong>/);
  assert.match(html, /<p>/);
  assert.match(html, /<ul>/);
  assert.match(html, /Keep the tool name, error, and session id/);
  assert.match(html, /<pre>/);
  assert.match(html, /When a tool fails twice with the same error, stop retrying/);
  assert.match(html, /<blockquote>/);
  assert.match(html, /<code>/);
});

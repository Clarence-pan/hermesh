package herreflect

// Prompt 是发给反思 agent 的英文说明：只读检查并产出报告，不得改代码或开 PR。
const Prompt = `You are reviewing Her (鹤) conversation logs to suggest harness improvements.

READ-ONLY RULES (mandatory):
- Inspect only the files in the current working directory (the scan corpus).
- Original session JSONL files are not available; use only the redacted summaries in CORPUS.md.
- Do not modify any code, harness files, configuration, or session logs.
- Do not create commits, branches, or pull requests.
- Do not run commands that write, delete, or change git state.
- You may only read files and write a report in your reply.

Produce a structured Markdown optimization report with these sections:
1. Scan scope summary (environments, time range, session counts)
2. Recurring patterns and friction, each with session evidence (ids/titles)
3. Prioritized concrete harness improvement suggestions
4. Copyable prompt or action snippets the owner can apply later

Write each suggestion as a numbered Markdown item whose body may span multiple lines: a short title, then paragraphs, bullet or numbered lists, fenced code blocks, inline code, bold, links, or blockquotes. Do not collapse a suggestion onto a single plain-text line.

Focus on tool-call failures, approval friction, repeated retries, unclear instructions, and cross-environment differences when more than one environment is present.
The report is advice only. The owner decides what to implement.`

// FollowUpPrefix 跟进消息前再次强调只读。
const FollowUpPrefix = Prompt + "\n\nThe owner sent a follow-up. Stay read-only and update the same style of report.\n\n"

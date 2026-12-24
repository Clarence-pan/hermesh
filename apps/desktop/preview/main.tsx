import "../src/renderer/src/i18n";
import { I18nextProvider } from "react-i18next";
import { createRoot } from "react-dom/client";
import { i18n } from "../src/shared/i18n";
import { ReflectionPage } from "../src/renderer/src/her/Reflection";
import type { ReflectionAPI, ReflectionEvent } from "../src/renderer/src/her/reflectionApi";
import { StoreHandleProvider } from "../src/renderer/src/store";
import "../src/renderer/src/styles.css";
import "../src/renderer/src/her/her.css";

// 预览用假后端：范围选择 → 执行流 → 报告，对着 fixture 会话摘录。
const REPORT = `# Her harness reflection

## Scan scope summary

- **Studio Mac**: 2 sessions in range
- **Office Linux**: 1 session in range

Total sessions: 3. Tool-failure signals: 2. Approval signals: 1.

## Recurring patterns and friction

- \`deploy api\` on Studio Mac: 1 tool-failure signals, 1 approval signals. Evidence: sess-fail
- \`retry bash\` on Office Linux: 1 tool-failure signals, 0 approval signals. Evidence: sess-retry

## Prioritized harness improvement suggestions

1. **Surface tool-failure clusters**

   Repeated failures should stop after two identical errors so the owner can tighten a skill or connector.

   - Keep the tool name, error, and session id
   - Do not retry the same command blindly

   \`\`\`
   When a tool fails twice with the same error, stop retrying and report the error, the tool name, and the session id.
   \`\`\`

2. **Reduce approval friction**

   Read-only tools currently ask too often. Prefer allowing \`read\` without a prompt.

3. **Compare environments**

   A failure that appears on only one machine is likely local setup, not harness design.

   > Advice only. The owner decides what to implement.

## Copyable prompt snippets

\`\`\`
When a tool fails twice with the same error, stop retrying and report the error, the tool name, and the session id.
\`\`\`

This report is advice only. No code or harness files were changed.
`;

function sleep(ms: number) {
  return new Promise((r) => setTimeout(r, ms));
}

const mock: ReflectionAPI = {
  async scope() {
    return [
      { machineId: "mac", machineName: "Studio Mac", local: true, online: true, herEnabled: true, lastScanAt: new Date("2026-12-20T08:00:00Z"), lastSessionCount: 4 },
      { machineId: "linux", machineName: "Office Linux", local: false, online: true, herEnabled: true, lastSessionCount: 0 },
    ];
  },
  async start() {
    return "run-preview";
  },
  async watch(_id, signal, onEvent) {
    const emit = (ev: Partial<ReflectionEvent> & { kind: string }) =>
      onEvent({ runId: "run-preview", text: "", toolName: "", toolStatus: "", reportMarkdown: "", watermarkUpdated: false, ...ev });
    const steps: Array<Partial<ReflectionEvent> & { kind: string }> = [
      { kind: "progress", text: "Scanning Her session logs" },
      { kind: "tool", toolName: "scan_sessions", toolStatus: "running", text: "Studio Mac" },
      { kind: "tool", toolName: "scan_sessions", toolStatus: "done", text: "Studio Mac: 2 sessions" },
      { kind: "thinking", text: "Reviewing scanned sessions for repeated tool failures and approval friction." },
      { kind: "tool", toolName: "read", toolStatus: "running", text: "CORPUS.md" },
      { kind: "finding", text: "Tool failures and approval waits show up across the scanned sessions." },
      { kind: "report", reportMarkdown: REPORT, text: REPORT, watermarkUpdated: true },
    ];
    for (const step of steps) {
      if (signal.aborted) return;
      await sleep(180);
      emit(step);
    }
    await new Promise<void>((resolve) => signal.addEventListener("abort", () => resolve(), { once: true }));
  },
  async send(_id, text) {
    window.dispatchEvent(new CustomEvent("reflect-follow", { detail: text }));
  },
  async stop() {},
};

void i18n.changeLanguage("zh-CN");
createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <StoreHandleProvider>
      <div className="her" style={{ height: "100vh" }}>
        <ReflectionPage api={mock} onBack={() => undefined} onClose={() => undefined} />
      </div>
    </StoreHandleProvider>
  </I18nextProvider>,
);

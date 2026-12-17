- **Think before coding:** State assumptions and trade-offs explicitly. When a requirement is ambiguous, ask rather than guessing; push back if a simpler approach exists.
- **Simplicity & surgical scope:** Solve only what was asked with the least code—no speculative abstractions, flags, or impossible-case handling. Touch only lines required by the task; mention unrelated dead code instead of deleting it.
- **Verify end-to-end:** Define verifiable checks before editing and test real user-facing entrypoints alongside unit tests. Run `make lint` before calling work done.
- **Live session stream:** `sessionTranscript` keeps `REASONING` as a collapsible `thinking` row and tags each tool call `pending` / `running` / `done` / `failed`. Do not drop those items again. Compact projections keep reasoning text. Desktop (`packages/core`), iOS (`HermeshKit`), and Android (`sessions`) are separate copies — a change to one has to land in the others.
- **Read-only side conversation:** the session ⋯ menu (desktop, iOS, Android), next to Fork Session. It forks the current chat, then dispatches one English prompt that forbids continuing the task or mutating anything, in plan mode except QwenPaw. ACP copies the provider session with `ForkOnResume` and uses `session/fork` only when the agent advertises it; otherwise the next turn uses the existing handoff.
- **Pinned agent+model:** stored with the other composer choices (desktop `session-composer`, iOS `threadComposer`, Android `SessionChoiceStore`). Newest pin first, at most 24. The model picker shows that section above the providers.
- **ACP agent pid:** the conversation's ACP child pid and hostname live on `Session.agent_pid` / `agent_host` (0 / empty when that process is gone). Desktop inspector, iOS and Android session info show it and can copy the pid. Login, model list, title, and import ACP processes are not attached to a conversation.
- **Session list time filter:** Today / last 3 / 7 / 30 days / All (default All) on the session-list header. Window is local midnight: today starts at local midnight; last N days starts at local midnight N−1 calendar days ago (same rule as `WorkPeriod.firstDay`). Activity time is `updatedAt`, else `createdAt`. Pinned rows and the open session use that same window; the open conversation stays selected. Persisted with the other list prefs (`main-view.timeFilter`, iOS `sessions.timeFilter`, Android `sessions.timeFilter`). Logic lives in `packages/core/src/sessionTime.ts`, `HermeshSessions`, and Android `sessions` — keep the three copies together.

## Updates

Hermesh self-update checks, downloads, and installs are off by default.

- Go: `update.Enabled()` in `internal/update`. Background polling (`Background`, `Manager.Start`, `CheckNow`), `hermesh` / `hermeshd update`, and remote `Trigger` all no-op without contacting the release server. A test build (`-X internal/update.testInterval=...`) or `HERMESH_UPDATES=1` turns this back on for the updater's own tests.
- Desktop: `updatesEnabled()` in `apps/desktop/src/shared/update.ts` is the same switch. The packaged app does not set the feed URL, poll, or download unless `HERMESH_UPDATES=1`. Check-for-updates menu items, the About check link, and the auto-download setting are hidden when it is off.
- Left as-is: version-skew "needs an update" pages (they do not fetch a release), install-script links, and opt-in coding-agent maintenance (`provider` auto-update uses a version baked into the binary, not the Hermesh release feed).

## Upstream

Fork `main` includes `hermeshai/hermesh` `main` through `f80b5069` (#276, 2026-12-16). When merging upstream, keep the fork-only OMP bits already on main: `Paths: []string{".local/bin/omp"}` in `internal/runtime/acp/agents.go`, and the `"OMP"` title in `apps/desktop/index.js`. Pi, live thoughts, the read-only side conversation, and the pinned model picker stay on their own branches until those PRs land.

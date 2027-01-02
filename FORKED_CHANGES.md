# Fork 相对上游的变更

对比：`Clarence-pan/hermesh` `main` vs `hermeshai/hermesh` `main`。条目均按 `git merge-base` / `git log` / `git diff` 与代码核对。

| 项 | 值 |
| --- | --- |
| 共同祖先（上次同步） | `393d6467c001118a25d13c0cf3e24c59a4c7c7c3`（2027-01-02，「test(kernel): import into a group's root with a date that does not expire」；此前 `43d7be9d` 用 Environments 页和侧边栏 Reminders 替换 Overview） |
| Fork `main` HEAD | 基于 `fb5098cfb6bcc6801921cb7ec6edb16d06bc0e9c` 合入上游 `393d6467` 的同步分支（2027-01-02） |
| 相对祖先 | fork 多 158 commit；`git diff --stat 393d6467`：625 files，+83361 / −23703 |
| 上游现状 | `upstream/main` 为 `393d6467`（2027-01-02），已合入本同步分支 |

上游已有、本 fork 仅保留增量的：OMP 编码代理本身已在上游；fork 另加 `Paths: []string{".local/bin/omp"}`（`internal/runtime/acp/agents.go`）和桌面打包标题 `"OMP"`（`apps/desktop/index.js`）（#1）。

## Her / Agent 能力

- **Pi 编码代理**（#2）：ACP 走 `pi-acp`，需 PATH 上有 `pi`。`internal/runtime/acp/agents.go`，`packages/ui/src/agents.ts`。
- **实时思考与工具状态**（#3、#5）：会话流保留 `thinking` 行，工具调用标 `pending` / `running` / `done` / `failed`。`packages/core/src/transcript.ts`；iOS / Android 同步。
- **只读旁路对话与进度摘要**（#5、#27、#30）：会话 ⋯ 菜单可开只读 fork；桌面右侧多标签 sidecar，并从左侧任务列表隐藏。进度摘要同一菜单、文档图标。与上游旁聊（`/btw`、`SideChat`）并存。`packages/core/src/readonlyFork.ts`，`apps/desktop/src/renderer/src/session/SidecarPanel.tsx`。
- **置顶 agent+model**（#5、#10）：选择器顶部最多 24 条，行首显示该模型所属 agent 标志。桌面在上游行内 Agent 切换器之上保留该分区，iOS `threadComposer`，Android `SessionChoiceStore`。
- **ACP 进程 pid**（#7）：会话记录 `agent_pid` / `agent_host`（protobuf 字段 50/51；上游旁聊字段顺延为 52/53），检查器可复制。`internal/kernel/agent_proc.go`。
- **Her 日志页**（#9）：Settings 旁第四页，独立投影约 2000 行。`packages/her-client/src/logs.ts`，iOS `HermeshHer/Logs.swift`，Android `her/Logs.kt`。
- **定时任务进边栏**（#11）：routine 运行映射为普通会话，`lineage.relationship` 为 `routine`，带时钟标记。`internal/kernel/routine_session.go`，`internal/herhost/routine.go`。
- **模型降级链**（#12、#13、#14）：主模型 + 有序 fallback（`set_fallbacks`）；连续失败跳过 1 小时。旧 Her 提示需更新，并显示运行中版本与 commit。`her/crates/her-core/src/failover.rs`，`apps/desktop/src/renderer/src/her/FallbackEditor.tsx`。
- **Code mode / `run_code`**（#15、#23）：默认关闭；仅 opted-in 模型看到 QuickJS `run_code`。`her/crates/her-code/`，`her/crates/her-core/src/code_mode.rs`，`docs/design/her-codemode.md`。
- **触发任务**（#45）：与定时任务并列；检查脚本、轮询间隔、跳变/直接触发、错误重试。`her/crates/her-server/src/triggers.rs`，`TriggersPanel` / `TriggersPage`。
- **对话反思**（#36）：跨环境只读扫描 Her JSONL，出 Markdown / HTML / 建议报告。`internal/herreflect/`，`apps/desktop/src/renderer/src/her/Reflection.tsx`。
- **`session_list` 父子归属**（#47）：始终返回 `parent_session_id`（根会话为 JSON `null`）；mesh `session_list` 带 `is_own`，提示勿跨树 `session_send`。`internal/cli/output.go`，`her/crates/her-server/src/mesh_host.rs`。
- **Tavily 密钥**（#8）：`tvly-dev-` / `tvly-prod-` 整串发送；先 Bearer，被拒再试 body `api_key`。`her/crates/her-core/src/web_search/sources/tavily.rs`。

## 客户端与 UI 交互

- **会话列表时间过滤**（#6）：今天 / 3 / 7 / 30 天 / 全部，按本地午夜。`packages/core/src/sessionTime.ts` 及 iOS / Android 副本。
- **macOS 侧栏快捷键**（#18）：主快捷键改为 ⌘B，旧 ⌃⌘S 留在隐藏菜单项。`apps/desktop/src/shared/keys.ts`。
- **`@` 项目提及**（#39、#42）：按 `machineId`+`projectId` 绑定环境；`/` `@` `$` 建议改为浮层。`packages/core/src/projectMentions.ts`，`internal/projectmention/`。
- **快捷技能引用**（#29）：Her 与编码代理 composer 用 `/` 或 ＋ 引用技能。`packages/core/src/skills.ts`，`internal/kernel/skills/`。
- **提示词片段**（#32）：本机 `$slug` 多行短语。`packages/core/src/snippets.ts`。
- **智能语音输入**（#31）：桌面与 iOS，BYOK 调百炼 `qwen-audio-3.1-asr-flash`。`packages/core/src/voice.ts`。Android 无此入口。
- **HTML / 源码行号标注**（#35、#38）：仅桌面预览；发送附带 `[HTML annotations v1]` / `[Source annotations v1]`。`htmlAnnotations.ts`，`sourceAnnotations.ts`。
- **可选中文件路径**（#41）：侧栏与 Her 预览路径可拖选复制。`SidePanel` / `ChangesView` / `.fpv-name`。
- **轻量模式**（#37）：仅桌面，销毁主窗口释放渲染进程，托盘与 hermeshd 保留。入口在 Environments 标题右侧羽毛按钮。`apps/desktop/src/main/lightweight.ts`。

## 运行时、沙箱与工作区

- **默认关闭自更新**（#4）：`update.Enabled()` / `updatesEnabled()`，需 `HERMESH_UPDATES=1` 或测试构建才访问发布源。`internal/update/update.go`，`apps/desktop/src/shared/update.ts`。
- **Jev 风格自动审批**（#16）：`hermeshd.toml` `[auto_approval]`，默认 `off`。`internal/autoapproval/`，`docs/design/hermeshd-auto-approval-jev.md`。
- **macOS sandbox-exec**（#28、#44）：默认关闭的黑名单隔离；profile 写入串行化，ENOENT 不再误判为缺运行时。`internal/sandbox/`。iOS 无沙箱设置页。
- **沙箱外 bash**（#33）：可选 `allow_unsandboxed_exec`；每次仍须人工 Allow Once / Deny。`internal/unsandboxed/`，`her/crates/her-tools/src/builtin/unsandboxed.rs`。
- **独立临时工作区**（#34、#46）：`[workspace] unique_dirs` 默认开；目录名 `tmp-` + 8 位十六进制（共 12 字符）。`internal/workspace/config.go`。
- **磁盘剩余空间监视**：Linux / macOS / Windows 按 `[disk]` 间隔检查；警告与临界两级横幅；临界时拒绝新建工作树。横幅在桌面 / iOS / Android / Harmony 的 Environments 页。`internal/diskmon/`，`MachineStatus.disk_space`。

## 工程、脚本与配置

- **Fork 身份**（#19）：图标底部 `FORKED` 条；iOS bundle id `io.hermesh.ios.forked`，中继默认 APNs topic 同步。桌面 bundle id 仍为 `com.hermesh.app`。`apps/desktop/scripts/forked-icon.mjs`。
- **CI**（#22）：PR 按改动文件路由，并固定构建 iOS、macOS arm64、Linux amd64。Harmony HAP 仅在 `apps/harmony` 有改动时跑；该 job 打 unsigned HAP，不依赖签名密钥。`.github/workflows/ci.yml`。
- **合入后修补**：iOS / Android 编译与 lint（#21、#25）、`run_code` worker 启动（#23）、birthday transport 测试 TURN 重试（#24）。
- **其它仍留在 diff 中的小修**：项目图标校验 git index checksum（`internal/projecticon/list.go`）；站点登录卡片早到不丢（`her/crates/her-core/tests/cards.rs`）；live-view 交接前等待 console 事件（`her/crates/her-browser/src/session.rs`）。

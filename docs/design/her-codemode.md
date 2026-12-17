# her 代码编排（codemode）设计

状态：已按主人的决定实现（2026-12-17）。下面第 0.1 节是落地结果；更早的「第一期中止脚本」「禁止控制面工具」「质量门槛」不再有效。

读者：决定要不要做、做到哪一档的主人。文中「已核对」指本文撰写时读过的代码或打开过的公开页面；「未在 her 上测量」指外部数字不能当成 her 的收益。

## 0. 结论

**her 对「codemode」是部分支持，不是完整支持。**

今天模型可以在同一条回复里发出多个工具调用，内核会按读/写锁并行或串行执行，但**每一次工具的正文都会进入下一轮上下文**。浏览器另有一套 QuickJS 脚本（`browser_js`，默认关闭），只能编排浏览器动作。`bash` 可以跑一段 shell，不能把 MCP、子代理、文档工具当成带类型的函数来调用，输出仍然进上下文。没有一种面向全部工具（内置、延迟加载、MCP、子代理）的脚本，让模型写一小段程序把多次调用串起来，并且只把脚本的最终输出送回模型。

**已实现：默认关闭、按模型打开、只有嵌入式 JavaScript。** 运行时复用现有 QuickJS 工作进程的隔离方式（`her-browser-repl`）。脚本内部调用走同一套审批，需要人点允许时暂停脚本并等人（自动批准也走现有流程）。中间结果写入日志，不写入送给模型的消息。没勾选的模型继续用今天的原生工具调用。

不要把外部文章里的「省 37% / 81% token」写成 her 的承诺。那些数字的任务、工具和模型都不是 her 的。her 自己只有一次模拟模型的浏览器对照：三页翻页从 5 轮模型请求降到 3 轮，同时多了一次脚本审批（见第 2.7 节）。

## 0.1 已落地的决定

主人定了这些，实现按此为准：

1. **总闸默认关。** 配置 `[code] enabled = false`。没有任何模型被预勾。用户自己勾哪些模型能看见 `run_code`。没有质量门槛，也不按品牌预选。
2. **只有 JavaScript。** 隔离的 QuickJS 工作进程（`her code worker`，测试里进程名不是 `her` 时改走进程内）。没有 Python。
3. **需要批准时暂停脚本。** 先放下 `tool_gate` 的写锁，走现有批准（含自动批准）。同意后重新拿锁再执行。拒绝或无人能批，把错误交回脚本。不在持锁时等人。
4. **聊天只显示一条 `run_code`。** 内部每次调用带 `parent_call_id`，出现在桌面、iOS、Android 的日志页。不写入送给模型的历史。
5. **除 `run_code` 自身外，现有工具都能从脚本调用**（内置含 `bash` / `write` / `edit`、MCP、子代理、浏览器等）。权限和批准规则不变。
6. **超时与 bash 相同。** 默认 120 秒，上限 600 秒（`bash_default_timeout` / `bash_max_timeout`）。界面只展示，不单独配置。
7. **单次工具调用上限。** 默认 10，用户可改。界面在超过 100 时警告。硬上限 1000（`CODE_MAX_CALLS_HARD`），超出的值被夹住。超限中止整段脚本，已完成的调用不回滚，错误文本交回模型。`searchTools` / `describeTool` 不计次。
8. **脚本错误不计模型降级。** 降级到未勾选的模型后，工具列表去掉 `run_code`，回到原生工具调用。
9. **旧 her。** `set_code_mode` 是新的 `Op`。旧进程回答 unknown variant 时，客户端沿用已有的「Her 是旧构建；如需要请更新，然后重启 Her」。不提高 `PROTOCOL_VERSION`。

## 1. 现状：工具循环里已经有什么

### 1.1 一轮对话怎么跑

`her/crates/her-core/src/task.rs` 的 `run_task` 是会话循环：组上下文、向当前模型要一条回复、若带 `tool_calls` 则执行、把每条结果记入会话日志，然后进入下一轮，直到模型不再调用工具、达到 `max_turns`、或 Bot 用 `send_to_user` 收尾。

工具结果进入上下文的路径：

1. `tool_exec::execute_batch` 返回 `ToolResultMessage`。
2. `run_task` 对每条结果 `session.record(EntryKind::message(Message::ToolResult(...)))`（约第 878–882 行）。
3. 下一轮 `session.build_context()`（`her/crates/her-core/src/context.rs` 的 `entry_message`）把这些 `ToolResult` 接回模型消息。`details` 字段注明不送给模型（`her/crates/her-llm/src/types.rs` 的 `ToolResultMessage`），`content` 会送。
4. 单条结果在进历史前被截断。默认预算约 10_000 token（按 4 字节/token 估算），全文另存文件（`her/crates/her-tools/src/truncate.rs`）。截断之后的正文仍然留在上下文里，直到压缩。
5. Bot 在空闲、且供应商缓存已冷的时候，会把较早的大段工具输出折成约 180 字的桩（`context.rs` 的 `fold_settled_entry`，`FOLD_MIN_CHARS = 600`）。这只发生在 Bot、且是事后折叠，不能代替「执行过程中就不把中间结果送进模型」。

所以：**省掉的是单条超长输出的尾巴，省不掉「为了把 A 的结果抄进 B 的参数」而多出来的整轮推理。**

### 1.2 工具从哪来、怎么分发

| 来源 | 模型怎么看见 | 谁执行 | 代码位置 |
|---|---|---|---|
| 内置基础工具 | 直接出现在工具列表：`read` / `write` / `edit` / `bash`，由 `tools.enabled` 控制 | `Tool::execute` | `her/crates/her-tools/src/builtin/`，列表在 `her/crates/her-core/src/tool_list.rs` |
| 子代理 | `spawn_agent`、`send_message`、`list_agents`、`stop_agents`（`agents.enabled`） | 另开一个会话，报告以邮件回到父会话 | `her/crates/her-core/src/agents/` |
| 延迟组（浏览器、桌面、文档、搜索等） | 不在常驻列表里。`tool_search` 返回定义，`call_tool` 执行 | 内核工具转调真正的工具 | `her/crates/her-core/src/mcp/tools.rs`，分组在 `deferred.rs` |
| MCP | 同上，或在服务器未延迟时直接注册。名字形如 `mcp__github__create_issue` | `her-mcp` 的 `call_tool` | `her/crates/her-mcp/src/server.rs`，包装在 `her/crates/her-core/src/mcp/` |
| 例行任务 | Bot 的 `manage_routine` | her 自己的未列出会话；守护进程把它镜像成普通会话 | `her/crates/her-core/src/routine.rs`，`her/crates/her-core/src/agents/run.rs`，`internal/herhost/routine.go` |

工具契约在 `her/crates/her-tools/src/tool.rs`：`spec()` 给出 JSON Schema，`kind()` 是 `ReadOnly` 或 `Mutating`，`origin()` 区分内置和 MCP。MCP 的 `readOnlyHint` 只用于并行，不用于信任（`her/crates/her-mcp/src/types.rs`）。

`call_tool` 会按参数里的名字改判 `kind_for` / `origin_for`，所以延迟工具走的仍是那件工具自己的审批，而不是一律当成未知 MCP。

### 1.3 同一轮里的并行，以及它不是脚本

`her/crates/her-core/src/tool_exec.rs` 的 `execute_batch`：

- 预检是串行的：修参数、查工具、算 `authorities`、跑 hook、必要时向用户要批准。
- 通过预检的调用用 `join_all` 一起启动。
- 只读调用拿 `session.tool_gate` 的读锁，改动调用拿写锁，因此改动调用彼此互斥，也与只读调用互斥（`session.rs` 的 `tool_gate: RwLock`）。
- 同时真正在跑的调用还有一个信号量，容量是 `config.max_parallel_tools`，默认 8（`kernel.rs` 构造会话处，`config.rs` 约第 721 行）。
- 结果按调用顺序回到历史。下一次模型请求看得到这一批的全部正文。

这能减少「彼此独立的只读调用」的等待，模型仍然要先把所有参数一次写完，也仍然要在下一轮读完全部结果。依赖上一步输出的循环（翻页、聚合、过滤）做不到。

Claude Code 的公开逆向分析描述了类似的分批：连续的只读调用并行，写入单独成批，默认并发约 10（[claude-code-from-source.com 第 7 章](https://claude-code-from-source.com/ch07-concurrency/)，次级来源，不是 Anthropic 官方文档）。her 已经有这一层。codemode 要补的是另一层。

### 1.4 两处「像脚本」的现有能力

**`browser_batch`**（`her/crates/her-core/src/browser.rs`，`BrowserBatch`）：有序的浏览器步骤，最多固定步数。只预先批准第一步；后面的步骤若需要新的批准就停，并告诉模型改走单步工具。结果是一整段文本，仍作为这一次工具调用的 `content` 进入上下文。没有循环，也没有一般计算。

**`browser_js`**（`her/crates/her-core/src/browser_repl.rs`，运行时 `her/crates/her-browser-repl/src/runtime.rs`）：模型提交 JavaScript，在 QuickJS 里跑，通过宿主桥调用页面动作。`rquickjs`，内存上限 64 MiB，栈 2 MiB，文本输出 64 KiB，图片最多 4 张。超时默认 30 秒、上限 120 秒。`browser.repl_enabled` 默认 **false**，且项目配置不能把它打开（`config.rs` 约第 256、1631 行）。站点权限在脚本执行中逐次检查；碰到未批准的站点，脚本停止，并要求模型改用单步浏览器工具去要批准。`browser.script_enabled`（默认 true）是页面内脚本，和这个 REPL 不是同一件事。

这是仓库里最接近 codemode 的实现，范围只到浏览器。通用工具、MCP、子代理不在这个 VM 里。

**`bash`**（`her/crates/her-tools/src/builtin/bash.rs`）是 `Mutating`。模型可以写一段 shell，把很多文件操作塞进一条命令。审批按 shell 分析（`her/crates/her-core/src/approval.rs` 的 `evaluate_bash`）：`manual` 下只读命令和 allow 规则放行，其余询问；`auto` 下在操作系统沙箱里跑（macOS `sandbox-exec`，Linux `bwrap`，`her/crates/her-tools/src/sandbox.rs`），保护路径、工作区外写入、提权和 `escalate: true` 仍要问人。输出进上下文（头尾保留，全文落盘）。shell 里没有 `tools.read()` 这种受审批的工具绑定；模型若在 shell 里再去调 her，就绕过了工具层。

### 1.5 批准、日志、例行任务、降级

批准是最后注册的 `before_tool` hook（`approval.rs` 的 `ApprovalPolicy`）。模式为 `manual` / `accept-edits` / `auto` / `bypass-permissions`。无人能批准时（非交互、例行任务、子代理在没有审批人的运行里），需要询问的调用直接失败，文案要求模型不要重试（`tool_exec.rs` 的 `NO_APPROVER`）。子代理的询问排队，整棵树一次只问一个问题。

日志页是另一条投影，不是聊天 reducer。桌面 `packages/her-client/src/logs.ts` 把思考、工具参数、进度留下，丢掉 `text_delta`；环大约 2000 行。iOS `packages/HermeshKit/Sources/HermeshHer/Logs.swift`、Android `apps/android/her/src/main/kotlin/io/hermesh/her/Logs.kt` 是各自的拷贝，规则要一起改。日志数据来自第二路 `bots/open`，排除 `text_delta`（以及移动端前台才维持这条连接）。`hermeshd` 把 `session/op` 当 JSON 转发，自己不保存 op 枚举（`internal/herhost/allow.go`）。旧的 her 二进制遇到不认识的 op（例如 `set_fallbacks`）会返回 serde 的 unknown-variant；客户端把它说成「Her 是旧构建，请更新后再重启」。

例行任务：her 发出 `routine_started` / `routine_event` / `routine_ended`，守护进程镜像成 `lineage.relationship = routine` 的普通会话（`internal/herhost/routine.go`）。该会话不接受用户消息。脚本若在例行任务里跑到「需要询问」，应按现有非交互规则失败，不能弹出一个没有人看的批准。

模型降级已经在主线上（协议 `Op::SetFallbacks`，`her/crates/her-core/src/failover.rs`，桌面 `apps/desktop/src/renderer/src/her/FallbackEditor.tsx`）。链是「主模型 + 有序后备」，每个槽有自己的模型和思考强度。连续 3 次失败（超时算，上下文溢出不算）后跳过 1 小时，健康写在会话日志里。切换记一条 `model_failover`，日志页能看到。脚本运行失败是工具错误，按今天的 `run_task` 不会记成模型失败；这个区分必须保持（第 5.6 节）。

## 2. 外部做法（带来源）

下面只写打开过的页面里有的机制和数字。her 没有复现这些实验。

### 2.1 Pi 的 codemode

来源：[Pi Codemode 文档](https://docs.pi.dev/latest/codemode)，[包说明](https://github.com/earendil-works/pi/blob/main/packages/codemode/README.md)，[CLI 说明](https://docs.pi.dev/latest/cli)。已核对页面。

- 一个工具 `codemode`。输入是异步函数体的 JavaScript，不是 JSON，也不是 Markdown 代码围栏。默认关闭，用 `+codemode` 打开。
- QuickJS（编成 WebAssembly）。没有 Node、文件系统、网络、定时器。对外只有注入的 `tools.<name>(args)` 和少数全局对象。
- 只有脚本输出（`return` / `text()` / `console`）回到模型。嵌套工具调用不进模型上下文。
- 嵌套调用仍走宿主的 hook 和权限检查（工具实现注释，[tool.ts](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/src/extensions/codemode/tool.ts)）。
- 工具发现放在脚本里：`searchTools`、`describeTool`、`ALL_TOOLS`，避免把全部 schema 塞进系统提示。
- 限额：输出 token、超时、输出字符上限（文档写 16_777_216 字符或 100_000 次输出调用后失败）、`store`/`load` 只在成功时提交。
- 文档没有给出跨任务的 token 节省百分比。

和 her 的契合点：her 已经有 QuickJS 工作进程；延迟工具也已经用 `tool_search` 把定义留到用时。Pi 把「发现」放进脚本，正好接上这件事。

### 2.2 Cloudflare Agents Code Mode

来源：[2025-09-26 博客](https://blog.cloudflare.com/code-mode/)（Kenton Varda、Sunil Pai），[2026-03-24 Dynamic Workers](https://blog.cloudflare.com/dynamic-workers/)，[代码示例](https://developers.cloudflare.com/dynamic-workers/examples/codemode/)，[MCP 连接器文档](https://developers.cloudflare.com/agents/tools/codemode/mcp/)，[仓库说明](https://github.com/cloudflare/agents/blob/main/packages/codemode/README.md)。已核对。

机制：把 MCP 工具转成 TypeScript API，模型只看到一个「执行这段代码」的工具。代码跑在 V8 isolate 里，默认没有出网（`globalOutbound: null`），只能通过 RPC 回到宿主再调 MCP。`console.log` 的汇总结束后返回模型。Isolate 每次新建，启动大约几毫秒、内存大约几兆（博客对容器的对比，不是 her 的测量）。

数字要分开看：

- 2025-09 的文章讲的是定性收益（工具更多、中间结果不必穿过模型），文中没有 81% 这个比例。
- [WorkOS 2025-12-11](https://workos.com/blog/cloudflare-code-mode-cuts-token-usage-by-81) 记录了一次演示：单事件任务少 32% token，创建 31 个日程的任务少 81% token。这是一场演示，不是多任务对照实验。
- 2026-03 的 Cloudflare 文章把「81%」当作已展示的结果复述。示例页写「up to 80%」。
- 同一篇 2026-03 文章还说 Cloudflare 自己的 MCP 把两千多个 API 收成 search + execute 两个工具、大约 1,000 token。这是定义体积，不是任务执行的 token。

her 跑在用户自己的机器上，没有 Cloudflare 的 isolate 服务。可借鉴的是「类型化 API + 沙箱里没有网络 + 只回传最终日志」，不是「用 Dynamic Worker Loader」。

### 2.3 Anthropic 程序化工具调用（PTC）

来源：[研究博客 2025-11-24](https://www.anthropic.com/research/advanced-tool-use)，[平台文档](https://platform.claude.com/docs/en/agents-and-tools/tool-use/programmatic-tool-calling)，[代码执行工具](https://platform.claude.com/docs/en/agents-and-tools/tool-use/code-execution-tool)。已核对。

机制：在支持的模型上，Claude 写 Python，在代码执行容器里调用被标记了 `allowed_callers` 的工具。容器里的函数是 async，返回工具结果的文本；中间结果留在容器里，只有代码的 stdout 进入 Claude 的上下文。每次内部调用对客户端仍是一次 `tool_use`（带 `caller`），由客户端执行后把 `tool_result` 喂回容器，而不是喂回模型。文档写明 `allowed_callers` **不是安全边界**，模型仍可能直接调用。Haiku 4.5 接受该工具类型，但不支持程序化调用。

博客给出的内部数字（Anthropic 自己的复杂研究任务，不是公开基准的完整表）：

- 平均用量从 43,588 token 降到 27,297，约 37%。
- 内部知识检索从 25.6% 到 28.5%；GIA 从 46.5% 到 51.2%。

同一篇文章里的 Tool Search（按需加载工具定义）是另一项功能：示例里把约 77K token 的预加载降到约 8.7K（他们称之为 85%），Opus 4 的 MCP 评测从 49% 到 74%，Opus 4.5 从 79.5% 到 88.1%。her 的 `tool_search` 已经在做「定义不要常驻」。codemode 不应把全部 MCP schema 又塞回系统提示，否则会抵消这块。

博客也写了不划算的情况：单次调用、模型必须看见每一步结果、结果本身很短。

### 2.4 DeepSeek Harness

来源：官方仓库 [tools/README.md](https://github.com/deepseek-ai/deepseek-harness/blob/47f943859bef60e4160492346772ded9b24f765a/packages/core/tools/README.md)、[tool-registry-ptc/README.md](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/core/tool-registry-ptc/README.md)、[tool-catalog 里的 `run_code`](https://github.com/deepseek-ai/deepseek-harness/blob/47f94385/docs/tool-catalog.md)。已核对这些文件页。第三方转述（例如把 Code Mode 改名过程写成故事的博客）不作为机制依据。

- 配置 `tools.mode`：`native`（默认）、`code`、`both`。
- `code` 时模型只能直接调用 `run_code`。程序体是异步函数，第一方运行时是可擦除语法的 TypeScript；仓库另有 Python SDK 渲染器，PTC 根注册表要求 `language: typescript`。
- 脚本里 `await tools.name(args)`。只读可重叠，改动调用是屏障。默认 `maxParallelSubCalls` 10，`maxSubCallsPerMinute` 1024（按超时折成这一次程序的总次数，不是滑动窗口）。
- 失败变成程序可见的 `ToolCallError`（工具名 + 消息）。拒绝和失败不把内部错误码塞进代码契约。副作用不回滚。
- 只有打印和返回值重新进入模型上下文。
- 仓库页没有给出 token 节省百分比。

对 her 的直接含义：DeepSeek 自己的 harness 把「代码编排」做成传输层，原生工具调用仍可并存（`both`）。her 的主人用 DeepSeek，第一期应保持「脚本是额外工具，原生调用继续可用」，而不是切到「只能写代码」。

### 2.5 smolagents 与 CodeAct

来源：[CodeAct 论文](https://arxiv.org/abs/2402.01030)（Wang 等，2024；摘要写在 17 个 LLM、API-Bank 和新基准上，CodeAct 比当时常见的文本/JSON 动作最高大约高 20 个百分点成功率），[smolagents 导览](https://huggingface.co/docs/smolagents/guided_tour)，[安全执行说明](https://huggingface.co/docs/smolagents/tutorials/secure_code_execution)。已核对。

`CodeAgent` 让模型写 Python 片段，工具是普通函数。本地执行器用自己的 AST 解释器限制 import 和步数。Hugging Face 写明：**这不是安全沙箱**；本地执行有提示注入、误生成和资源耗尽的风险；隔离要靠 E2B 或 Docker 这类远程/容器执行。论文的 20 个百分点是他们的动作空间对比，不是 token 账单，也没有覆盖 2026 年的 DeepSeek / GLM / Qwen / MiniMax。

her 若嵌入 CPython 或「受限 exec」，就落在他们明确说不安全的那一档。第一期不采用。

### 2.6 中文模型会不会写这种脚本

已核对的公开对照是 [E-Bench](https://arxiv.org/pdf/2607.23722)（arXiv 页面给出的版本日期为 2026-07-26）。323 个会改状态的合成任务（王者荣耀、QQ 音乐、腾讯会议），评分是数据库 diff。E-Bench-Code 在同样任务上多给一个 `exec_code`：模型写 Python，把领域 MCP 工具当函数调用。没有 `query_sql`。11 个模型共用一个 harness。

论文报告（Avg@3，三次试验的平均成功率）：

| 模型 | 只有 MCP 工具 | 加上 `exec_code` | 绝对变化 |
|---|---:|---:|---:|
| GLM-5.2 | 52.32% | 60.99% | +8.67 点 |
| Qwen-3.7-Max | 50.88% | 61.92% | +11.04 点 |
| MiniMax-M3 | 41.07% | 46.85% | +5.78 点 |
| DeepSeek-V4-Pro | 34.47% | 47.68% | +13.21 点（论文写相对约 38.3%） |

论文同时给出，11 个模型、三个领域平均：MCP 工具调用次数从 60.42 降到 15.86（约 73.8%），智能体轮数从 14.87 降到 9.87（约 33.6%）。准确率上升和调用次数下降是一起出现的。Pass3（三次全对）即使有代码，最差仍是 21.13%（表里 MiniMax-M3 的 E-Bench-Code Pass3）。论文写 Gemini 和 Opus 把大约九成交互放进代码，排名因此上升；代码帮的是「会用代码的模型」。

这些数字 **不能** 外推成「her 打开 JS 脚本后 DeepSeek 会省同样比例的 token」。任务是腾讯产品的合成环境，语言是 Python，工具是那套 MCP，不是 her 的 `read`/`bash`/浏览器。它支持三件设计选择：

1. 代码编排对这四家里的每一个都提高了任务成功率，所以值得做成可选项，而不是假定中文模型不会写代码。
2. 提升幅度和可靠性差很多。MiniMax 的 Pass3 仍然很低。默认全开不合适。
3. 论文没有比较 JavaScript 和 Python。DeepSeek Harness 第一方运行时是 TypeScript，Python 是另一套渲染器。her 第一期用 JS 是工程理由（见第 4 节），语言是否拖累某个模型，要用 her 自己的题测，测完再决定要不要加 Python。

本文没有找到一份把「同一批 her 工具、JS 沙箱、DeepSeek/GLM/Qwen/MiniMax」放在一起的公开评测。这部分标为 **her 上未测**。

### 2.7 her 自己已有的小对照

`docs/herbot-browser-computer-use-research.md` 第 3.2 节（2026-12-15）：模拟模型、本地三页、自动权限、站点已允许。分步导航 5 轮模型请求；QuickJS 一次脚本 3 轮，并多一次脚本审批。拒绝批准时脚本路径不会打开目标页。作者写明：这省的是模型和工具之间的往返，没有证明用户等待缩短 40%；审批若慢过省下的两轮，脚本可能更慢。模拟模型不代表真实模型会把脚本写对。

## 3. 目标与非目标

### 目标

1. 模型可以写一段短脚本，在一次模型往返里按数据依赖调用多个现有工具（含 MCP），用普通语言做过滤、聚合和循环。
2. 送给下一轮模型的，是脚本的最终输出（有预算上限）。中间工具正文留在日志和落盘文件里，供人和日志页查看。
3. 每一次内部调用仍经过今天的参数检查、hook 和批准策略。脚本不能成为绕过 `manual` / 沙箱 / 保护路径的通道。
4. 日志页能看到脚本里的每一次调用（参数、进度、结果、耗时），桌面、iOS、Android 同一规则。
5. 按模型开关。降级到未打开的模型时，该模型走原生工具调用。
6. 能量化：下一轮请求的输入 token、任务轮数、墙钟、任务是否做对、内部调用次数、被留在上下文之外的结果字节数。

### 非目标（第一期明确不做）

- 替换原生工具调用，或要求所有模型改用脚本。
- 把 `browser_js` 的页面定位器 API 并进通用脚本。浏览器动作若要被脚本调用，走现有 `browser_*` 工具，站点判断保持在那些工具里。
- 在脚本里 `spawn_agent`、`send_to_user`、`manage_routine`、`stop_agents`。这些会改会话控制流，和「一段纯计算」不是同一类副作用。
- 嵌入 CPython、Deno、Boa、wasmtime 组件模型，或接云端 isolate。
- 脚本跨调用的持久 `state`（Pi 的 `store`、浏览器 REPL 的 `state`）。第一期每次执行都是新 VM。
- 为了脚本改 hermesh 的自更新开关，或让例行任务开始接受用户消息。
- 用外部论文的百分比当作发布标准。

## 4. 方案比较

| 方案 | 运行时 | 和 her 的关系 | 安全 | 模型是否写得来 | 判断 |
|---|---|---|---|---|---|
| A. 嵌入 JS，QuickJS 工作进程 | 已有 `rquickjs` 与帧协议（`her-browser-repl`） | 再做一个不带页面 API 的 worker，宿主桥改成「调用工具」 | 进程边界 + 无 fs/net；VM 逃逸的爆炸半径小于进程内 eval。QuickJS 历史上有过沙箱问题，所以不要进程内嵌在内核里 | JS/TS 训练数据多。DeepSeek Harness 与 Pi、Cloudflare 都选了 JS/TS。中文模型对 JS 的成功率 **her 上未测** | **第一期采用** |
| B. 进程内 Boa 或 deno_core | Boa 是纯 Rust JS；deno_core 带 V8 | 新依赖，和浏览器 REPL 两套引擎 | Boa 成熟度低于 QuickJS 的既有隔离；V8 隔离强，二进制和异步桥更重 | 同 JS | 不在第一期。V8 留作「QuickJS 逃逸演练失败」之后的备选 |
| C. 进程内或本机 Python | CPython，或 smolagents 式 AST 解释器 | her 没有 Python 运行时 | HF 写明本地解释器不是沙箱。`bwrap` 包一层 Python 可以限制文件系统，启动和依赖（用户机器上的 python）不稳定 | E-Bench 证明这四家能写「调用工具的 Python」。是否比 JS 更稳，**未测** | 第二期可选，且必须是单独进程或容器，不能 `exec` 进 her |
| D. WASM（wasmtime 跑 QuickJS 或 Pyodide） | Pi 把 QuickJS 编成 WASM | 多一层客户机边界 | 比原生 rquickjs 更清晰 | 同脚本语言 | 有价值，但 her 已有「独立进程 + 帧协议」。第一期用进程边界换 WASM 的工程量 |
| E. Lua / Rhai | Rhai 易于嵌进 Rust | 新语言 | Rhai 的能力模型适合白名单 | 训练数据远少于 JS/Python。中文模型写 Rhai 的成功率没有公开对照，**预期差，未测** | 不采用 |
| F. 轻量「批量工具调用」 | 无新运行时。一个工具提交有序的 `{name, arguments}` 列表，内核按现有 `execute_batch` 跑 | 和 `browser_batch` 同类，推广到全部工具 | 审批模型现成 | 不要求写代码。弱模型也能用 | **不作为主方案**。她今天已经能在一条回复里发多个工具调用。批量列表仍然要求模型事先写好全部参数，结果仍会进上下文，除非再发明一套投影语言。投影语言会变成一个更差的编程语言。弱模型继续用原生并行调用即可 |

建议就是 A，F 不单独立项。若评估显示某个常用模型写 JS 失败、写 Python 成功，再单独立项 C，接口保持「宿主桥 + 只回传最终输出」，让语言可替换（DeepSeek Harness 把 SDK 渲染和运行时拆开，这个拆法值得抄）。

## 5. 建议设计

### 5.1 模型看见什么

新增一个内置工具 `run_code`，放进常驻工具列表，但仅当**当前生效模型**打开了代码编排（第 5.6 节）。描述保持很短，说明：

- `code`：异步函数体，顶层 `await` 和 `return` 有效。不要 Markdown 围栏。内核可以剥掉一整段 ``` 围栏再执行，这是唯一的自动修复；修完仍失败就把语法错误退回模型。
- `summary`：给人看的一行说明，出现在工具标题和日志里。

系统提示 **不要** 附上全部工具的 TypeScript。脚本里提供：

- `await tools.<js 名>(args)`：调用一件当前会话能调用的工具。不是合法标识符的字符变成 `_`，与 Pi 相同；重名则该次调用失败并列出候选。
- `searchTools(query, { limit, namespace })`：复用 `tool_search` 的目录（内置延迟组 + MCP），结果留在 VM 里。
- `describeTool(name)`：从 `ToolSpec` 的 JSON Schema 生成一份 TypeScript 声明（参数、必填、描述）。MCP 工具用同一生成器，名字用会话里的完整工具名。
- `text(value)` / `return`：写入回给模型的输出。
- `console.log`：只进日志页的进度，不进模型输出（避免模型用日志绕过输出预算）。若实现更简单，第一期也可以让 console 进入输出并占用同一预算；二选一，推荐分开。

`describeTool` 的声明是提示，运行时不检查 TypeScript。真正校验仍是现有工具的 `prepare_arguments` 和 schema。生成器必须稳定：同一 schema 每次得到同一段文本，避免无意义的缓存失效。

延迟工具不必先被模型 `tool_search` 一次。脚本里 `describeTool("browser_navigate")` 或直接 `tools.browser_navigate(...)` 都走 `call_tool` 那条查找。这样定义 token 留在 VM，不进模型。这是相对「把 Cloudflare 式整份 SDK 放进提示」的改动，原因是 her 已经为延迟加载付过设计成本（`mcp/tools.rs` 注释写明工具列表在整个会话中保持不变，是为了缓存）。

`run_code` 自己被脚本再次调用应当直接失败，避免递归脚本。

### 5.2 沙箱与资源限制

新 worker 从 `her-browser-repl` 的进程模型复制，不从它的页面 SDK 复制：

- 独立进程，stdin/stdout 帧协议。内核崩溃与 VM 崩溃隔开。取消时杀掉进程，与浏览器 REPL 超时后重启 worker 的做法一致。
- QuickJS：无 `require`、无文件系统、无网络、无 `setTimeout`。宿主只注册工具桥。
- 初始限额对齐浏览器 REPL，再按脚本场景收紧调用次数：内存 64 MiB，栈 2 MiB，墙钟默认 30 秒、硬顶 120 秒（与 `browser.repl_timeout` 同量级），回给模型的文本 64 KiB（超出则头尾保留并写明被截断，全文落在会话的 `tool-output` 目录，沿用 `truncate.rs`）。
- 内部工具调用次数默认 64，其中 `Mutating` 默认 8。超出则中止脚本，已完成的副作用保留（与 DeepSeek Harness「不回滚」一致），结果里写明停在第几次。
- 脚本内并行：只读调用可 `Promise.all`，并发不超过现有 `max_parallel_tools`（默认 8）。改动调用在脚本里也必须独占（实现上对 `Mutating` 加互斥）。不要在脚本里再发明第二套锁策略。
- 图片：第一期内部工具若返回图片，脚本只能收到一段说明（路径或「有一张图」）。不要把图片 base64 留在 VM 里再回传，避免绕过输出预算。模型需要图时，仍直接调用原来的截图工具。

配置放在 her 的 `config.toml`，例如：

```toml
[code]
enabled = false          # 总闸，默认关
timeout_secs = 30        # 1–120
max_calls = 64
max_mutating_calls = 8
max_output_bytes = 65536
```

总闸关闭时，任何模型都看不到 `run_code`。总闸打开仍要逐模型允许（第 5.6 节）。

### 5.3 权限、高风险操作、死锁

内部调用必须走今天的预检：`prepare_arguments`、`authorities`、`before_tool`、`check`、然后 `execute`。不要在 worker 里直接调 MCP 客户端。

**死锁约束（实现时必须遵守）。** `run_tool` 会在整个 `execute` 期间持有 `tool_gate` 的读锁或写锁，这把 `tokio::sync::RwLock` 不可重入。若 `run_code` 在持锁期间再次调用 `run_tool`，内部的只读/写入锁会把自己卡死。因此内部执行要走一条不再获取 `tool_gate` 的函数。外层 `run_code` 标成 `Mutating` 并持有写锁，这样脚本运行期间没有别的工具批次能插进来；脚本内部的只读并行只用信号量。这条写锁 **不能** 在等人批准时一直拿着，否则整个会话的工具都停住。

**已落地：遇到 `Gate::Ask` 时暂停脚本，不中止。** 先 `release` 写锁，再走现有 `request_approval`（自动批准也走这条）。同意后 `acquire` 再执行。拒绝、取消、无人能批，把原来的错误文本交回脚本，脚本可以 `catch`。已经成功的内部调用不回滚。下面关于「询问即中止」和「禁止控制面工具」的句子以第 0.1 节为准。

各权限模式与今天相同：该问的问，该放行的放行。脚本在询问处暂停，批准卡片照常弹出；同意后继续，拒绝则把错误交回脚本。`auto` 下的 `bash` 仍套现有沙箱。非交互会话没有人能批时，仍是 `NO_APPROVER`（文案含 “needs approval”），脚本收到这条错误。

除 `run_code` 自身外，不另列黑名单。`spawn_agent`、`send_to_user`、`manage_routine` 等都可以从脚本调用，并出现在日志页。`send_to_user` 不会在聊天里再冒一条气泡。

`bash` / `write` / `edit` 受现有模式和单次调用上限约束。每次改动仍走路径锁（`PathLocks`）和现有的保护路径判断。超限会中止整段脚本，即使脚本 `catch` 了普通工具错误。

### 5.4 日志页和客户端

用户在聊天里看到 **一次** `run_code`（标题用 `summary`，类别 `Execute`）。日志页看到内部每一次调用。

事件复用现有的 `ToolStarted` / `ToolRunning` / `ToolProgress` / `ToolCompleted` / `ApprovalRequested` / `ApprovalResolved`。脚本里的批准请求会发出，并带 `parent_call_id`。这些工具事件上的 `parent_call_id` 是可选字段（serde 默认空，旧客户端忽略未知字段）。内部调用的 `call_id` 形如 `{parent}:{n}`。聊天侧的 reducer 看到 `parent_call_id` 就不往对话里加行；批准请求除外，用户仍要点确认。

持久化：只把外部 `run_code` 记成一条 `ToolResult` 消息。`content` 是回给模型的脚本输出。`details` 放内部调用摘要（名字、参数摘要、是否错误、耗时、落盘路径），`details` 今天就不会送给模型。重开日志页时，从这条 `details` 展开子行。这样不必新增 `EntryKind`，旧 her 仍能读会话日志；旧 her 若恢复一个含 `run_code` 的会话，会把那一条脚本输出当普通工具结果，这是可接受的降级。不要把内部结果再 `record` 成独立的 `ToolResult`，否则 `context.rs` 会把它们全部送回模型，功能就失效了。

三份日志投影一起改：`packages/her-client/src/logs.ts`、iOS `packages/HermeshKit/Sources/HermeshHer/Logs.swift`、Android `apps/android/her/src/main/kotlin/io/hermesh/her/Logs.kt`。子行挂在父 `call_id` 下。第二路 `bots/open` 已经会收到工具事件（它排除的是 `text_delta` 一类），内部事件会自然流到打开着的日志页。聊天连接不改。

例行任务镜像：内部事件若包在 `routine_event` 里原样转发，桌面侧栏里的那次运行也能看到子调用。实现时要确认 `routine_event` 的负载是完整的 `EventMsg`，而不是被裁成一句摘要。`internal/herhost/routine.go` 的 `decodeRoutineEvent` 把 `event` 当原始 JSON 留下，裁剪若存在，会在更下游。第一期应抽一条例行任务集成测试：脚本的子 `ToolStarted` 能出现在镜像会话里。

### 5.5 协议与旧二进制

**已落地：新增 `Op::SetCodeMode`。** 会话中途生效，并写入会话日志。旧 her 对未知 variant 的回答由客户端显示既有的「Her 是旧构建」文案。配置 `[code]` 是新会话的初值（总闸关、名单空、`max_calls` 10）。

若以后要像降级一样在对话中途切换，再增加 `set_code_mode`，并沿用现有文案：旧构建回答 unknown-variant 时，客户端显示「Her 是旧构建；如需要请更新，然后重启 Her」。`hermeshd` 继续把 `session/op` 当 JSON 转发，不必在 Go 侧维护 op 列表。允许列表已经放行任意 `session/op` JSON（`internal/herhost/allow.go`）。

`parent_call_id` 是现有事件上的可选字段。生成类型的客户端应容忍缺省。不要为了这个字段提高 `PROTOCOL_VERSION`，除非某端的解码对未知字段直接失败——实现前用桌面、iOS、Android 的现有解码各确认一次。若有一端失败，就只在 `details` 里带子调用、不改事件结构，日志页在 `ToolCompleted` 时一次展开。那是退路，实时进度会差一些。

### 5.6 与模型降级（`set_fallbacks`）的配合

代码编排是 **模型槽的属性**，不是整个会话的一个布尔值。主模型和每一条后备各自有 `code: bool`，默认 false。

- 当前 `prepare_call_model` 选定的槽允许代码时，这一轮的工具列表包含 `run_code`。
- 降级切到未允许的槽时，下一轮工具列表去掉 `run_code`。模型切换本来就会换提示缓存；工具列表跟随生效模型，比「列表里留着一个这个模型不该用的工具」更安全。
- 切换记在现有 `ModelFailover` 上即可，不必新事件。日志页已有降级行。
- 脚本语法错误、内部工具失败、批准中止、超时，都是工具结果，`note_model_failure` 不增加计数。只有模型请求本身按 `failover.rs` 的规则计数（上下文溢出仍然不计）。
- 若主模型允许代码、后备不允许：任务进行中发生降级后，后续步骤退回原生工具调用。系统提示用一句环境更新说明「这一轮没有 run_code」，避免模型继续输出脚本却发现没有这个工具。`context.rs` 已有 `environment_update` 这种用户侧短消息（日期、Bot 名字），可以同样加一条，并在压缩时丢掉。
- 不要因为脚本失败就自动改写降级链。那是工具策略，不是供应商健康。

按模型打开的默认建议（主人可改）：总闸关。总闸打开后，仍没有模型被预勾。不在代码里写死「DeepSeek 可以、MiniMax 不行」。E-Bench 的差距只说明要测量，不能当名单。

### 5.7 设置界面

放在现有 Her 设置的模型区，紧挨降级编辑器，不新增第四个以外的页签（日志已经是第四个页签：桌面 `AssistantPanel` 的 `HerTab`，iOS / Android 的 `HerSettings`）。

- 总开关：允许代码编排。关时下面的勾选无效，工具不出现。
- 降级列表每一行增加一个勾选：「此模型可用代码编排工具」。窄屏用短标签「代码」。
- 限额用「高级」折叠，对应 `[code]`。默认值不必让人先看懂 64 和 8。
- 文案说明两句：中间结果在日志页；需要批准的步骤会使脚本停下来，改由一次单独的工具调用去问你。
- 三端同一份语义。桌面 `FallbackEditor.tsx` 是现成的落点；iOS、Android 的模型页与之对齐。

持久化：总闸、`max_calls` 和模型名单在 her 配置的 `[code]`，也由 `Op::SetCodeMode` 写入当前会话日志。勾选不挂在 `ModelFallbacks` 上。旧 her 拒绝这个 op 时，客户端显示既有的旧构建文案。超时不单独配置，界面展示 bash 的默认 120 秒和上限 600 秒。`max_calls` 超过 100 时界面警告，硬上限 1000。

### 5.8 和现有脚本能力的边界

| 能力 | 第一期之后 |
|---|---|
| `browser_js` | 保留。它有页面、定位器、跨调用 `state` 和站点 `Judge`。通用 `run_code` 不提供 `page` |
| `browser_batch` | 保留。短的浏览器序列不必强迫模型写 JS |
| `bash` | 保留。构建、测试、git 仍是一条命令。脚本里的 `bash` 是可选优化，受次数和沙箱约束 |
| 子代理 | 保留为模型的直接工具。脚本不能派生代理 |
| 例行任务 | 可以跑已允许模型上的只读脚本。询问即失败 |

## 6. 指标与评估

### 6.1 要记的数

每次 `run_code` 在 `details` 里写：

- `inner_calls`、`mutating_calls`
- `withheld_bytes`：内部结果 `content` 的字节数（这些字节没有进入模型消息）
- `output_bytes`：实际进入模型的脚本输出
- `duration_ms`、`outcome`：`ok` / `error` / `approval_stop` / `timeout` / `limit` / `cancelled`

这些加上现有的 `TurnCompleted.usage` 和 `turn` 序号，就能算：

- 每个任务的模型轮数
- 每一轮的输入/输出 token（已有 usage）
- 墙钟（任务开始到结束的事件时间戳）
- 被留在上下文外的字节，以及若按 4 字节/token 的估算会占多少（与 `truncate.rs` 的估算一致，标明是估算）

日志页可以在脚本行上显示「内部 N 次，未送入上下文约 K token」。这是给主人看的，不是给模型看的。

### 6.2 评估计划

分三层，前两层不花模型钱。

1. **内核测试（必须，用现有 `her-mock` 风格）。** 模拟模型固定返回一段脚本。断言：下一轮请求的消息里只有脚本输出，没有内部 `read` 的正文；只读内部调用可以重叠；第二次写入在第一次完成后；`manual` 下的 `write` 让脚本以 `approval_stop` 结束且文件未被第二次写入；`auto` 下的 `bash` 仍经过沙箱包装；调用次数上限会停；取消会杀掉 worker；`send_to_user` 在脚本里被拒绝；降级切换后工具列表不再含 `run_code`，且脚本失败不增加 `consecutive_failures`。
2. **逃逸测试。** 脚本不能 `read` 宿主文件、不能 `fetch`、不能在超时后继续跑。worker 被杀死后会话仍能接受下一条消息。这层失败则不能把总闸默认打开，也不能把功能标成可日常使用。
3. **真实模型，主人点头后再跑。** 固定一小套任务，每套都有「只使用原生工具」和「该模型允许 `run_code`」两臂，同一模型和思考强度。建议的任务类型：多文件里找一个符号并汇总引用；对一个 MCP 列表做过滤和计数；三次依赖上一步输出的读取。记录第 6.1 节的数，以及人判的对错。模型至少覆盖主人实际在用的 DeepSeek、GLM、Qwen、MiniMax 各一个当前型号，外加一个已知强于写代码的模型当对照（若账号里有）。JS 写坏的样本要留下（围栏、把工具当 Python、死循环），用来决定要不要第二期的 Python。

**建议的「可以考虑默认仍关闭、但允许主人打开」门槛**（数字是提案，不是测量结果）：在第 3 层任务上，允许代码的那一臂相对原生臂，输入 token 中位数下降至少 25%，任务做对的比例不差过 5 个百分点，逃逸测试全过，且 `approval_stop` 没有让墙钟中位数变差。差过这条线的模型保持不勾选。不要用 E-Bench 或 Anthropic 的 37% 代替这条线。

her 现有的浏览器三页对照可以重跑一遍真实模型，当作第 3 层的一个浏览器任务，但它测的是 `browser_js`，不能代替通用 `run_code`。

## 7. 分期、工作量、风险

下面是写设计时的分期。落地时主人要求一次做完：MVP、三端设置、暂停等人批准都在同一批里。第 0.1 节是最终行为。工作量按要动的部分说，不按日历。

### 第一期（MVP）

范围（设计时）：第 5 节里除「暂停等人批准」和「对话中途改 op」以外的全部。落地时这两项也做了。三端日志投影和设置 UI 一起改。

要新写的主要是：一个不含页面 API 的 QuickJS worker（体量和 `her-browser-repl` 同一量级）、JSON Schema 到声明文本的生成器、`run_code` 工具、一条不重入 `tool_gate` 的内部执行函数、`parent_call_id`、日志子行、第 6.2 节第 1–2 层测试。

触及的热路径：`tool_exec.rs`、`task.rs` 只在「不要把内部结果 record 进消息」这一点上。`context.rs` 若坚持 details 不进模型，可以不改折叠逻辑。

风险集中在死锁和「内部结果泄漏进上下文」。这两条有测试就能卡住。

### 第二期

- 设置 UI 三端，以及可选的 `set_code_mode` / 槽上的 `code` 字段走 `set_fallbacks` 扩展（旧 her 的提示文案）。
- 脚本在批准处暂停并恢复；先放下 `tool_gate`。
- 日志行上的节省估算。
- 若第 3 层显示 JS 明显差于 Python：单独进程的 Python 运行时，同一宿主桥。仍不把 CPython 链进 her 进程。

### 第三期（有测量再开）

- 脚本跨调用的小块 JSON 存储。
- 从 `run_code` 调用浏览器工具（仍走 `browser_*` 的站点策略），评估后决定 `browser_js` 是否还要独立存在。
- 更细的并发和配额。

### 风险

| 风险 | 为什么严重 | 第一期的约束 |
|---|---|---|
| 脚本绕过批准 | 一次循环可以放大写入或 MCP 副作用 | 每次内部调用走现有批准；询问时先放锁再暂停；调用次数硬顶 |
| QuickJS 逃逸 | 进程内逃逸可能碰到宿主 | 独立进程；桥以外不注册能力；逃逸测试不过不交付 |
| 死锁 | `tool_gate` 不可重入 | 内部路径不再加锁；外层持写锁且不在持锁时等人 |
| 上下文泄漏 | 功能失效，token 不降反升 | 只 `record` 外部结果；测试检查下一轮请求字节 |
| 不可调试 | 聊天里只有一行，用户以为没做事 | 日志子行 + `details` 可重放；三端一起改 |
| 模型写坏脚本 | 多一轮失败，比直接调工具更贵 | 默认关；按模型开；失败不计入降级 |
| 批准中止使脚本更慢 | 浏览器对照里已经出现 | 工具说明写清；指标看墙钟，不只看 token |
| 旧客户端 / 旧 her | 恢复会话或未知字段 | `set_code_mode` 被旧 her 拒绝时用既有文案；事件字段可选；内部结果放在已有 `details` |
| 提示缓存 | 工具列表随降级变化 | 接受，与换模型同一类；不用巨大 SDK 去污染每一轮 |
| 例行任务无人批准 | 脚本停在询问上，任务失败 | 与今天的非交互工具相同，只读脚本可用 |

## 8. 当时请主人定的问题

这些问题已按第 0.1 节定完，留在这里是为了对照设计时的选项。

1. 总闸默认关闭、且没有任何模型被预勾。已定：是。
2. 只有 JavaScript。已定：是，不加 Python。
3. 需要批准时暂停脚本等人，不中止后改发单独调用。已定：暂停，并先放下 `tool_gate`。
4. 聊天记录里只显示一条 `run_code`，内部调用在日志页和 `details`。已定：是。
5. 脚本里的 `bash` / `write` / `edit` 以及其余工具（除 `run_code`）按现有权限放行。已定：全部可调用。
6. 第 6.2 节的质量门槛。已定：不设门槛，用户自己决定勾哪些模型。
7. 三端日志是否同一期。已定：桌面、iOS、Android 一起做。
8. 评估用的真实模型由谁来跑、用哪些端点？本文不发起付费调用。

## 附录：来源

已打开并据此写机制或数字的页面：

- Pi：<https://docs.pi.dev/latest/codemode>，<https://docs.pi.dev/latest/cli>，<https://github.com/earendil-works/pi/blob/main/packages/codemode/README.md>
- Cloudflare：<https://blog.cloudflare.com/code-mode/>，<https://blog.cloudflare.com/dynamic-workers/>，<https://developers.cloudflare.com/dynamic-workers/examples/codemode/>，<https://workos.com/blog/cloudflare-code-mode-cuts-token-usage-by-81>
- Anthropic：<https://www.anthropic.com/research/advanced-tool-use>，<https://platform.claude.com/docs/en/agents-and-tools/tool-use/programmatic-tool-calling>
- DeepSeek Harness：<https://github.com/deepseek-ai/deepseek-harness/blob/47f943859bef60e4160492346772ded9b24f765a/packages/core/tools/README.md>，<https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/core/tool-registry-ptc/README.md>
- smolagents / CodeAct：<https://arxiv.org/abs/2402.01030>，<https://huggingface.co/docs/smolagents/tutorials/secure_code_execution>
- E-Bench：<https://arxiv.org/pdf/2607.23722>
- Claude Code 并发（次级来源，非官方文档）：<https://claude-code-from-source.com/ch07-concurrency/>

her 内的对照：`docs/herbot-browser-computer-use-research.md` 第 3.2 节。

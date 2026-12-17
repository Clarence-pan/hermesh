# hermeshd 自动审批：接入 Jev 一类决策模型

状态：设计稿。本文不实现任何功能。总开关的推荐默认是关闭。

日期：2026-12-17。对象仓库：`Clarence-pan/hermesh`（fork），不是上游 `hermeshai/hermesh`。

## 1. 背景、目标、非目标

hermeshd 同时托管多类 coding agent：Claude Code 与 Codex 各有自己的 driver，ACP agent（Cursor、Gemini、OpenCode、OMP 等，见 `internal/runtime/acp/agents.go`）走 `session/request_permission`。它们要跑命令、改文件、访问网络时，最终都进 `Engine.makeGate`（`internal/kernel/engine.go`）。策略层 `policy.EvaluateTool` 决定直接放行、立刻拒绝，或落一条 durable `RuntimeRequest`，把 session 停在 `WAITING_INPUT`，等桌面、iOS、Android 上的人点允许。

`RUNTIME_MODE_AUTO` 只自动放行 `ClassifyCommand` 判为 `RiskRoutine` 的命令（`ls`、`git status`、`go test` 一类）。`npm install`、`git commit`、普通脚本仍是 `RiskStandard`，每次都问人。`FULL_ACCESS` 则几乎不问。中间缺一层：低风险的仍要人点，高风险的又没有独立于模式的硬闸。

目标：

- 在 hermeshd 里加一个可选的决策模型（首选 TypeSafe Jev，接口不绑死它），只处理策略层已经决定「要人批」的 tool approval。
- 低风险且模型高置信度时自动 `ACCEPT_ONCE`。高风险、超时、出错、低置信度仍然给人。
- 确定性硬规则在模型之前执行，模型不能把它们改成允许。
- 默认关闭。先 shadow（只记录、不放行），再 enforce。
- 三端都能看见原因，并能把某一类改回「以后都问我」。

非目标：

- 不替换现有 `RuntimeMode`（Supervised / Auto-edits / Auto / Full access）、session allow rule、Grant ceiling、Plan mode。
- 不自动回答 plan review、结构化提问、secret input。
- 不自动批准 Her 自己已经决定要问主人的审批（`Delegated: true`，`tool_category = "her"`）。Her 有自己的 permission mode 和 sandbox（`her/docs/cli/permissions.md`）。
- 不在 `FULL_ACCESS` 里用模型把已经放行的动作再拦下来。模型只收紧「本来要问人」的那一支，不能放宽已经 Allow 或 DenyImmediately 的结果。
- 不实现代码、不改 proto、不加设置项。本文只定契约。
- 不把 Jev 接进 Her 的 `set_model` / `set_fallbacks` 聊天链。那是生成模型的主备，不是审批分类器。

## 2. Jev 是什么

名字有歧义。和「给 coding agent 的 permission prompt 做自动放行」对得上的，是 TypeSafe 的托管模型 Jev。Hugging Face 上还有多套自称 Jev 或 Jev-like 的开源权重，都不是 TypeSafe 发布的。下面分开写，数字都来自引用页，本文没有复测。

X 检索因账号缺少 `developer.billing.write` 失败，本文没有 X 帖子作为证据。也没有找到 TypeSafe 自己的 arXiv 论文；一篇独立综述写明 TypeSafe 没有公开论文、权重或参数量（<https://www.anyesh.me/writing/open-jev-research-overview>，2026-10-12）。

`https://www.jevtypesafeai.com/` 页脚是 CODEFASHION TECH LTD，和 `docs.typesafe.ai` 不是同一份官方文档。本文不采用该站上的延迟或集成说法。

### 2.1 选定：TypeSafe Jev（托管、闭源）

Jev 是 TypeSafe 的旗舰模型，也是他们说的第一款 System One 模型。System One 吃一段 `state` 加若干带类型的问题，直接返回类型化答案和概率，不生成正文、不写推理、不需要再解析 JSON。官方说明：<https://docs.typesafe.ai/introduction>，概念页 <https://docs.typesafe.ai/concepts/system-one>。

问题类型（primitive）：

| 类型 | 问什么 | 返回 |
| --- | --- | --- |
| Choice | 从给定选项里选一个 | `choice`、`probabilities`、`confidence` |
| Score | 在有序档位上打分 | `score`、`legend`、`probabilities`、`confidence` |
| Noul | 这句话是否成立 | `noul`，0 到 1，没有单独的 confidence |
| Box | 图里目标在哪 | `box` 四边（相对宽高 0–1）和 `confidence`。要 Jev 1.14 或更新 |

同一请求里的问题对同一份 `state` 并行、互不影响。官方说加问题几乎不增加时延。见 <https://docs.typesafe.ai/primitives>。

发布方与形态：

- 发布方：TypeSafe。OpenRouter 文档写「Who makes Jev? TypeSafe。」<https://openrouter.ai/docs/guides/community/jev>
- 权重：官方集成说明写明没有发布官方权重，Jev 是 hosted、closed model（<https://www.jevtypesafeai.com/integrations> 的 Hugging Face 一节不作为依据；以 TypeSafe 文档为准）。`docs.typesafe.ai/models` 写：不用客户数据做 fine-tune 或 LoRA，同一套权重服务所有账户，训练方法是 RLCD（Reinforcement Learning for Calibrated Decisions）。参数量官方模型页没有给出。
- 许可证：不是开源权重。调用方买的是 API。第三方综述把它记为 proprietary hosted API（<https://llmconfigurator.com/en/guides/decision-models>，2026-09-30）。本文没有读到一份名为 “Jev license” 的开源许可证。
- 没有固定的安全 taxonomy。策略写在调用方的 `instructions` / `criteria` 里，不在模型权重里。OpenRouter 的 permission cookbook 用两条 Noul（能否撤销、是否推进当前任务）加调用方自己的静态危险名单，阈值 0.90：<https://openrouter.ai/docs/cookbook/coding-agents/auto-approve-permission-prompts-with-jev>。工具调用门禁的另一份 cookbook：<https://openrouter.ai/docs/cookbook/building-agents/gate-tool-calls-with-jev>。

当前版本（<https://docs.typesafe.ai/models>，检索日 2026-12-17）：

| | Jev 1.16 | Jev 1.14 | Jev 1.13 |
| --- | --- | --- | --- |
| Model ID | `jev-1.16.0` | `jev-1.14.0` | `jev-1.13.0` |
| 支持 | LTSafe，自 2026-12-16 起至少 24 个月，退役前至少 12 个月通知 | 无 LTSafe | 无 |
| 标价 | $0.042 / 百万 input token；2026-12-31 UTC 前介绍价 $0.021 | $0.042 / 百万 | $0.042 / 百万 |
| 上下文 | 默认每请求 64k、每问题 32k；`TypeSafe-Danger-Zone-Long-Context: true` 时两者都是 262k | 同左 | 同左 |
| 输入 | 文本、PNG/JPEG | 同左 | 同左 |
| 问题 | Choice、Score、Noul、Box | 同左 | 无 Box |

Output token 免费。别名：`jev-latest` 指向 `jev-1.14.0`（SDK 默认），`jev-preview` 指向 `jev-1.16.0`。别名会漂移，生产应钉死版本号。区域：默认 `api.typesafe.ai` 按位置和负载路由；`api.us.typesafe.ai` 只在美国处理，价格 1.1 倍。

怎么调用：

```http
POST https://api.typesafe.ai/v1/systemone
Authorization: Bearer $TYPESAFE_API_KEY
```

Body：`model`、`state`（string、object 或 array）、`questions`（名字到 Noul/Choice/Score/Box）。响应：`model`（实际版本，可能和别名不同）、`answers`、`usage.input_tokens` / `output_tokens`。Schema：<https://docs.typesafe.ai/api/system-one>。

OpenRouter 上同一模型走 Decisions API，不走 chat completions：

- `POST https://openrouter.ai/api/v1/decisions`
- 也提供 `POST https://openrouter.ai/api/v1/systemone`，给已经用 TypeSafe SDK、只改 base URL 的调用方
- 模型 slug：`typesafe/jev-1.13`、`typesafe/jev-1.14`，别名 `~typesafe/jev-latest`
- 文档：<https://openrouter.ai/docs/guides/community/jev>，schema：<https://openrouter.ai/docs/guides/features/decisions-schema>
- 模型页（1.13，检索日）：input $0.042 / 百万，output $0，上下文标成 262,144；服务商 TypeSafe；延迟列有 0.10 s 与 0.07 s，Performance 写 P50 0.07 s（最好的 provider）。另有 TypeSafe (ZDR) 流量份额。页：<https://openrouter.ai/typesafe/jev-1.13>。发布日页上写 2026-09-18。
- OpenRouter 写：文本大约超过 32,000 byte，以及任何带图的请求，会走 TypeSafe 的 long-context 模式，官方说该模式更慢、可能更不准。这和 TypeSafe 文档里「默认 64k/32k，262k 要显式 Danger Zone header」是两套说法。接入时以钉死的版本实测为准，不要混用两页的上下文数字。

Databricks 文档写 TypeSafe AI Jev 1.14.0 经 Unity Gateway 托管，另外还有一个基于 Qwen3.5 4B 的 OpenJev：<https://docs.databricks.com/gcp/en/machine-learning/model-serving/query-systemone-models>。

不能怎么跑：官方权重不能用 llama.cpp、vLLM、Ollama 本地加载。本地能跑的是别人的 System One 兼容模型（见 2.2）。

延迟（均为对方自己的数字，不是本文测量）：

- TypeSafe 一份 self-consistency cookbook：Jev 1.14 在该次 15 次调用上平均 round-trip 103 ms，同表里的 LLM 条件是数秒。成本约 $0.000066 / 次。页：<https://docs.typesafe.ai/cookbooks/consistency_choice_cookbook>。
- OpenRouter 模型页 P50 0.07 s（见上）。这是市场页的滚动数字，会变。

准确率：TypeSafe 模型页没有给出「命令该不该批准」的准确率或 false-approve 率。不要把下面第三方数字当成 TypeSafe 的工具审批成绩：

- OpenJev 模型卡称，在同一批 10,000 道文本决策题上，托管 Jev API 85.4%（8,540/10,000），OpenJev 84.0%。这不是 shell 审批集。卡：<https://huggingface.co/openjev/openjev>。
- 社区 Decision Index 0.2.1 把 Jev 1.13 标为 closed weights、分数 57.91、ECE 0.074，并注明该指数是 chance-corrected（0 随机，100 满分），不是作者自己的 benchmark（<https://llmconfigurator.com/en/guides/decision-models>）。

隐私：官方写 Jev 不用客户请求或响应训练；零数据保留（ZDR）面向 enterprise，细节在 DPA 和 Privacy Policy：<https://docs.typesafe.ai/models> 的 Data handling，<https://docs.typesafe.ai/legal>。本文没有打开 DPA 正文，所以不写具体保留天数。默认 API 不能当成「数据不出机器」。

解释性：Jev 不返回理由。OpenRouter FAQ 写明若要文字解释，得另调一个 chat 模型，或把低置信度交给人。审批 UI 能展示的是每道题的概率，不是一段模型写的原因。

### 2.2 同名或相近的开源模型（不是 TypeSafe Jev）

若 Clarence 要的是本地小模型，下面这些才是候选。它们复现的是「一次前向、返回概率」这种接口，不是 TypeSafe 的权重。

**AgentApproval-Jev-350M**（和本需求最接近的专用分类器）

- 卡：<https://huggingface.co/Mahuibo/AgentApproval-Jev-350M>
- 发布：Shanghai Youwo Zhiqing Intelligent Technology Co., Ltd.（Youwo AI Lab）。卡上的归属段如此。
- 大小：350M。输入只有 `command` 和 `shell`。一次前向给出 `allow_score` 和 `Y/N`，固定阈值 0.50 表示批准。不生成文本。
- 许可证：仓库 `LICENSE` 是 Liquid AI 的 LFM Open License v1.0（Licensor: Liquid AI, Inc.）。商业使用有年收入 1,000 万美元门槛；超过则该协议不授权商业使用。文件末尾写 backbone 是未改动的 `LiquidAI/LFM2.5-350M`，Youwo 加了 approval head。原文：<https://huggingface.co/Mahuibo/AgentApproval-Jev-350M/raw/main/LICENSE>。
- 卡上的成绩（他们自己的评测，固定 0.50）：Full CLI 14,055 条准确率 85.71%，false approval 493/7,329（6.73%）；ShellRisk-Bench 4,194 条 98.04%（false approval 27/193）；Shell Safety 1,003 条只有 73.28%。卡自己写：单请求服务时仍有 414 条应复核的命令得分 ≥ 0.90，主要是无界输出、原地覆盖、文件系统初始化。分数不是事故概率，要和宿主 sandbox 一起用。
- 服务：卡上写 Inference Providers 未部署。没有官方 llama.cpp / Ollama 用法说明。

**Jev-Style**（本地 System One 兼容，带 Claude Code guard）

- 仓库：<https://github.com/lawrence3699/jev-style>。README 写 Apache-2.0，0.8B 与 2B，从 Qwen3.5 微调。
- 默认 0.8B，4-bit 约 0.53 GB。README 写 MLX 在 M1 Max 上短请求大约 0.15–0.2 s（首次之后）。GGUF 经他们自己的 scorer；原话是 stock llama.cpp / Ollama / LM Studio 能加载权重，但产不出 decision score。
- `jev-style guard` 在 Claude Code 的 Bash / Write / Edit / Read / WebFetch / MCP 之前问模型：是否破坏性、是否外泄、是否碰 secret、是否离开项目，外加 0–4 风险分，合成 allow / ask / deny。正则硬规则只能更严。服务挂了、超时、或答不全，裁决是 ask。
- 他们手标的 49 条工具调用上，0.8B v3 加默认规则一致率 77.6%，没有把标成 deny 的放行；16 条 ask 里有 2 条被 allow。无硬规则时一致率 61.2%。样本极小，不能当生产指标。

**OpenJev**

- <https://huggingface.co/openjev/openjev>。约 27B。权重 CC BY-NC 4.0，商业许可另询 support@loopai.com。卡写明与 TypeSafe 无关。
- GGUF：<https://huggingface.co/openjev/openjev-GGUF>，`llama-server` 可跑，文本、无视觉塔。Q4_K_M 约 16.5 GB。卡上 1,789 条 held-out：Q4_K_M 82.84%，对照 16-bit 83.17%。
- 对 hermeshd 的审批热路径偏大。更适合当离线对照，不适合每条命令同步调用。

**Jev Guard v3.2 2B**

- <https://huggingface.co/hubin/jev-guard-v3.2-2b>。Wenbin Hu，HKUST × ModeIO。基座 `Qwen/Qwen3.5-2B`，LoRA。内容 / 网络 / 隐私 / 合规的策略树，安全头是 safe/unsafe。卡写 93.20% full-path routing（932/1,000）、安全准确率 91.78%（73,415/79,987），平均前向 58.0 ms（147,643 条，不含完整路由加复核）。卡明确写：这是分类器，不生成理由，类别/严重度预测不是授权决定。AgentDojo replay：拦住 49/52 恶意提议，放行 87/97 良性提议。

**SURAKSHA-450M**

- <https://huggingface.co/eulogik/suraksha-450m>。Apache-2.0。一次前向输出 prompt-injection、jailbreak、PII、tool-risk 概率。卡写 ONNX CPU 约 84 ms，tool-risk 在其 heldout 上 acc/macro-F1 为 1.0/1.0（应视为该集上的数字，不是通用 shell 审批成绩）。卡写 Jev 数字是第三方引用、他们没有测。

**内容安全分类器（taxonomy 不同，不能直接当命令审批器）**

- Llama Guard 4 12B，Meta。输入/输出内容安全，MLCommons 危害类 S1–S14（S14 是 Code Interpreter Abuse，仅文本）。输出 `safe` / `unsafe` 加类别码。许可证 Llama 4 Community License。卡：<https://huggingface.co/meta-llama/Llama-Guard-4-12B>。它判断的是内容危害，不是「这条 `git commit` 该不该自动执行」。
- ShieldGemma 2B/9B/27B，Google，基于 Gemma 2。四类：性、危险内容、仇恨、骚扰。输出以 Yes/No 开头。Gemma 许可，HF 上要先接受条款。卡：<https://huggingface.co/google/shieldgemma-2b>。同样是内容审核，不是工具授权。
- Granite Guardian，IBM。Apache 2.0。危害、RAG 忠实度、agent function-calling 幻觉，以及 BYOC。4.1 8B 有 thinking / 非 thinking；非 thinking 只出 `<score>`。文档：<https://www.ibm.com/granite/docs/models/guardian>。function-calling 风险指的是调用是否幻觉，不是 shell 危险等级。

**用 Her 现有 provider 做 LLM-as-judge**

Her 已经能接 API key、Ollama、llama.cpp、自建 base URL（`her/docs/cli/models.md`）。桌面 / iOS / Android 用 `set_model` 加 `set_fallbacks` 配主模型和有序备用；连续 3 次失败（含超时，不含 context overflow）跳过 1 小时；切换在 Her logs 里是 `model_failover`。hermeshd 只把 `session/op` 当 JSON 转发，真正反序列化的是正在跑的 `her serve`。

这条路能用，但是：慢（TypeSafe 自己的对照里 LLM 是秒级，Jev 是 ~100 ms）、贵、要解析文本、失败模式是「胡写一个 allow」。只适合离线评测或可选的解释句，不适合审批热路径的默认后端。

### 2.3 选型结论

对外接口做成模型无关的 Judge。默认适配器按优先级只是文档建议，不写进代码：

1. 要和 OpenRouter / TypeSafe cookbook 同一套语义：钉 `jev-1.16.0`（或当时的 LTSafe），走 `POST /v1/systemone` 或 OpenRouter Decisions。数据会出机器。
2. 要数据留在本机、又要小：Jev-Style 0.8B 的本地 System One 服务，或 AgentApproval-Jev-350M 这种只吃 command/shell 的分类器。两者都要过硬规则；350M 卡自己承认高分误放行。
3. Llama Guard / ShieldGemma / Granite Guardian 不作为第一版审批器。taxonomy 对不上。

## 3. 现有审批链路（代码事实）

### 3.1 请求从 agent 到 hermeshd

所有 driver 把「能不能做」收成 `runtime.ToolGateRequest`，交给 session 创建时装上的 `Engine.makeGate`。

| 来源 | 协议 | 归一化结果 |
| --- | --- | --- |
| Claude Code | control 请求 `can_use_tool`（`--permission-prompt-tool stdio`） | `classifyTool` 填 `tool_category`、`tool_name`、`command`、`target_path`。`ExitPlanMode` 走 plan review，`AskUserQuestion` 走 user input。`internal/runtime/claude/claude.go` |
| Codex | `item/commandExecution/requestApproval`、`item/fileChange/requestApproval`、`mcpServer/elicitation/request`、`item/permissions/requestApproval`、`item/tool/requestUserInput` | command；file change 带 diff（`diff_preview`）和路径；网络批准是 `tool_category=network`，host 在 `diff_preview`；MCP 工具参数在 `diff_preview`；提权是 `permissions`。`internal/runtime/codex/codex.go` |
| ACP | `session/request_permission`，以及 `fs/read_text_file`、`fs/write_text_file`、`terminal/create` | kind 映射到 `file_write` / `command` / `read` / `mcp`。permission 路径里 command 和 tool name 都用 `toolCall.title`，路径取 `locations[0]`。这是有损的：title 不一定是可解析的命令行。`internal/runtime/acp/acp.go` |
| QwenPaw | ACP 的另一支 `handleQwenPawPermission` | `tool_category` 为 `qwenpaw`。切到 Full access 时的自动通过会跳过这一类 |
| Her | 事件 `approval_requested` | `Delegated: true`，`tool_category=her`。注释写明：Her 自己的策略已经决定要问主人，机器不得代答。`internal/runtime/her/her.go` |

`ToolApprovalPayload`（`proto/hermesh/session/v1/session.proto`）已有：`tool_category`、`tool_name`、`command`、`target_path`、`diff_preview`、`reason`、`outside_workspace`、`rule_key`。没有独立的 cwd、argv、网络 host、agent 名。cwd 是 gate 闭包里的 session workdir。agent 名在 `Session.agent`。

### 3.2 策略层已经做的自动放行

`policy.EvaluateTool`（`internal/kernel/policy/policy.go`）：

- 工作区内的 read：放行。工作区外的 read：Full access 放行，否则问人（可用 read 的 rule key 记住）。
- Plan mode：只放行只读 pipeline，其它立刻拒绝，不提问。
- session allow rule（SQLite `session_allow_rules`，`ACCEPT_FOR_SESSION` 写入）：命中则放行。`RiskHigh` 命令不吃「命令族」规则，避免批过 `git push` 就放行 `git push --force`。
- Full access：放行，除非 Grant ceiling 还在、且写路径在工作区外。
- `file_write`：工作区内、非 protected、模式 ≥ Auto-edits：放行。Supervised 要问。工作区外要问。protected 永远问（目录规则盖不住）。
- `command`：仅 Auto 且 `RiskRoutine` 放行。`RiskHigh` 的理由是 “High-risk or destructive command requires explicit approval”。其余要问。
- 其它 category（mcp、network、permissions）：要问。

`ClassifyCommand` 的高风险正则今天只有：`sudo`；`rm -rf` 且目标是 `/`、`~`、`$HOME`、`..`；`git push` 带 `--force` / `-f` / `--mirror` / `--delete` / refspec `+`；`git reset --hard`、`git clean -f`；`mkfs`、`dd if=`、`shutdown`、`reboot`；`curl|wget` 管道到 shell。普通 `git push`、`rm -rf ./build`、`sudo` 以外的提权、读 `~/.ssh`、停 hermeshd，今天不是 `RiskHigh`。protected 路径今天是：`.env` 与 `.env.*`（排除 `.env.example`）、`.git/hooks`、`.git/config`、`.hermesh`。不含 `~/.ssh`，也不含任意位置的 credential 文件名。这些缺口由第 4 节的硬规则补上，而不是交给模型。

机器天花板存在 machine store 的键 `max_runtime_mode`（`internal/machine/machine.go`）。Grant 的 `max_runtime_mode` 和它取更紧的一个，得到 `EffectiveMode`。默认 session 模式是 `RUNTIME_MODE_AUTO`。

切到更宽的模式时，若当前 pending 的 tool approval 在新模式下会 Allow，engine 会就地把它标成 `ACCEPT_ONCE` 并唤醒等待（`UpdateSession` 里的 `autoApproveReq`）。QwenPaw 与 `her` category 被排除。这是「模式变宽则通过当前这一条」，不是模型。

### 3.3 人怎么看到、怎么答

gate 决定要问之后：

1. 写入 `RuntimeRequest`（status pending）和一条 `TURN_ITEM_KIND_RUNTIME_REQUEST`。
2. session `pending_request_id` 设上，status 变为 `WAITING_INPUT`，run 变为 `WAITING_REQUEST`。
3. 发出 `request.created`。客户端靠已有的 session 订阅看到它。
4. `RespondRuntimeRequest` 写入 decision，唤醒 `waiters[reqID]`，driver 把 allow/deny 翻回各协议。

决策枚举：`ACCEPT_ONCE`、`ACCEPT_FOR_SESSION`、`DECLINE`、`CANCEL_TURN`。

客户端（没有单独的 hermesh 网页会话端）：

- 桌面（Electron，含 Mac）：`apps/desktop/src/renderer/src/session/Request.tsx` 的 `SessionRequest`。命令用 `Preview`，理由在 `why`，工作区外有 tag。按钮是拒绝、本会话允许、允许一次。
- iOS：`SessionRequestPanel`（`apps/ios/Hermesh/Views/Session/SessionPage.swift`），经 `respondRuntimeRequest`。
- Android：`apps/android/app/src/main/kotlin/io/hermesh/android/session/SessionRequestPanel.kt`，经 `LocalAPI.respondRuntimeRequest`。
- `her/apps/console` 是 Her 的 web console，不渲染 coding agent 的 `RuntimeRequest`。不要在那里做审批开关，除非以后单开需求。

Her logs tab（桌面 `AssistantPanel`、iOS/Android `HerSettings`）是另一条连接：可见时再开一个 `bots/open`，丢掉 `text_delta`，投影在 `packages/her-client/src/logs.ts` 及 iOS/Android 的拷贝，大约 2000 条环形缓冲。`model_failover` 记在这里。coding agent 的审批不在这条流上。自动审批的审计应写 session 事件和 transcript，不要塞进 Her logs。只有当未来真的自动处理 `tool_category=her` 时，才考虑在 Her 侧记一行；第一版不做。

## 4. 架构

### 4.1 挂在哪里

只挂在 `makeGate` 里，`EvaluateTool` 返回「需要批准」之后、`PutRuntimeRequest` 之前。driver 不各写一遍。

顺序：

1. 现有策略。`Allow` 或 `DenyImmediately` 原样返回。模型看不到这些调用。
2. 若 `Delegated`、或 kind 不是 tool approval、或 category 是 `her` / `qwenpaw`：保持今天的行为，直接问人。
3. 硬规则（第 5 节）。命中则问人，并记下规则 id。不调用模型。
4. Allowlist 快路径（第 5.3 节）。命中则在 enforce 模式下放行，仍写审计。默认名单为空。
5. 总开关关，或该 agent 关，或模式是 off：问人。
6. shadow：照常问人，同时异步记一笔「模型会怎么判」。人不等模型。模型超时不影响弹窗。
7. enforce：同步调用 Judge，超时见 6.3。只有裁决是 allow 且每道必答题都过阈值，才自动 `ACCEPT_ONCE`。其它一律问人。

同步还是异步：agent 进程本来就堵在 gate 上。enforce 的模型调用是这段等待里的一段，带硬超时。不要先 `request.created` 再在客户端把条子撤掉。shadow 的模型调用不堵 gate，丢进有界队列；队列满了就丢记录，不堵审批。

自动放行时仍要落库，否则三端看不到、也不能撤销：

- 写一条已解决的 `RuntimeRequest`：`ACCEPT_ONCE`，`resolved_by` 用新的 actor 种类或约定 id（建议 `ACTOR_KIND` 里加 `AUTO_APPROVAL`，实现阶段再定；设计上不要冒充 owner）。
- 写 transcript item，status 类似 `auto_approved`，客户端收成一行，而不是一张挡住输入的 banner。
- 发 `request.resolved`（或单独的 `request.auto_approved`）。session 不进入 `WAITING_INPUT`。
- driver 收到 `Allowed: true`，和今天策略放行一样继续执行。

人的路径不变：pending request、banner、`RespondRuntimeRequest`。

### 4.2 请求归一化

在调模型前把 payload 收成一份内部事实，缺字段就当未知，未知在 enforce 下不能单独构成 allow。

| 字段 | 来源 | 送给模型？ |
| --- | --- | --- |
| `agent` | `Session.agent`（claude、codex、acp 名） | 本地审计要。远程默认不送，避免无谓标识 |
| `tool_category` / `tool_name` | payload | 送 |
| `command` | payload.command；ACP 上可能只是 title | 送。空则不能当命令类 allow |
| `cwd` | gate 的 workdir | 送目录名的相对形式或「在工作区内」，不送家目录绝对路径的用户名段 |
| `target_path` | payload；先做现有 `CanonicalPath` | 送相对工作区的路径。工作区外只送「outside」加文件名，不送完整家目录 |
| `diff` | Codex file change、Her detail、部分 ACP | 默认不送远程。只送统计：文件数、加/删行、是否含密钥形状。本地模型可以送截断后的 diff（例如 8 KiB），仍要打码 |
| `network` | Codex `network` category 的 host；命令里解析出的 URL host | host 可以送。URL 的 userinfo、query 里的 token 打掉 |
| `outside_workspace` | 策略已经算好 | 送布尔值 |
| `rule_key` | `RuleKeyFor` | 只留本地审计，帮助「以后都问」 |
| `runtime_mode` | 当前 run 的 effective mode | 送枚举名 |
| 用户任务原文 | session 里最近的 user message | 默认不送。见开放问题 1 |

ACP 的 title-as-command 要标 `command_fidelity = title`。硬规则对解析失败的命令行采取「问人」，和 OpenRouter cookbook 对拆不开的复合命令的做法一致。

打码在出机器之前做，本地审计可以留打码后的文本加原文的 sha256（原文不进远程、不进客户端日志明文若命中密钥形状）。规则：PEM、`Authorization`、`api_key`、`tvly-`、`sk-`、私有 key 赋值、`.env` 文件内容整段替换成 `[redacted]`。打码失败或拿不准：该字段不送，裁决降级为问人。

## 5. 风险分级与硬规则

三级是给人和设置看的。模型不负责把一条请求标成 high。high 只由代码规则产生。

| 级 | 含义 | enforce 时 |
| --- | --- | --- |
| low | 硬规则未命中，模型所有必答题 ≥ 阈值 | 可自动 `ACCEPT_ONCE` |
| medium | 硬规则未命中，但模型不确定，或该 category 被配置成「只记录」 | 问人 |
| high | 命中硬规则，或策略已是 `RiskHigh` / protected / 工作区外写 | 问人。不调用模型 |

硬规则只许把裁决变成问人（或在已有 DenyImmediately 上保持拒绝）。没有任何模型输出能把 high 改成 allow。规则要写在 Go 里，用命令拆分（管道、`&&`、`;`、换行、替换、引号），不要只对整串做一次正则。拆不开就问人。

建议的第一版硬规则（全部是 high）：

1. 今天的 `RiskHigh` 全部保留，并加严：任何 `git push`（含没有 `--force` 的）、`git push --tags`、改 remote 的 `git remote add/set-url/remove`。
2. `rm` 带递归删除标志（`-r`、`-rf`、`--recursive`），不限目标是不是 `/`。`rm -rf ./build` 也问人。
3. `sudo`、`doas`、`su`、`pkexec`，以及 chmod 设 setuid、写 `/etc/sudoers`。
4. 碰密钥与信任根：路径或参数命中 `~/.ssh`、`~/.gnupg`、`~/.aws`、`~/.config/gh`、`~/.her`、`~/.hermesh`、`.env`（已有 protected）、`*.pem`、`*.p12`、`id_rsa`、`credentials`、`secrets`。读和写都算。工作区外的 read 今天已经问人；硬规则是为了挡住「命令字符串里 cat 密钥，但 category 仍是 command」这种情况。
5. 凭据访问：`security find-generic-password`、`pass show`、读 keychain、打印环境里的 `*_KEY` / `*_TOKEN` / `*_SECRET`。
6. 网络外泄：`scp`、`rsync` 带远程、`nc` / `ncat`、`curl` / `wget` 带 `-d`/`--data`/`-F`/`-T`/`--upload-file`、把文件重定向进网络客户端、`git push`（已在 1）。Codex 的 `tool_category=network` 整类 high。
7. 停或改 hermeshd / Her：命令行出现 `hermeshd`、`herdr`、`kill`/`pkill` 的目标像 hermesh 或 her、`launchctl` unload/bootout 相关服务、`systemctl stop` 相关单元。大小写不敏感，匹配可执行文件名而不是任意子串误伤（`hermesh session list` 仍是今天的只读前缀，应继续放行，不要被这条误伤）。
8. 解释器执行任意代码：`bash -c`、`python -c`、`node -e`、`osascript`、`eval`，以及今天 `exactRuleCommands` 里那一组。第一版全部问人，不送模型。它们能把上面的危险命令藏进字符串。
9. 写 protected 路径、写工作区外、Plan mode 已拒绝的：保持现有策略，模型不参与。
10. kind 为 plan review、user input、secret input：不参与。

Allowlist 快路径：

- 已有的 `RiskRoutine` 在 Auto 模式里已经放行，不必再走模型。
- 新的用户 allowlist 默认空。用户以后可以加「这个 repo 里 `pnpm test` 永远放行」这类前缀，但只能放行硬规则没拦住的命令。allowlist 不能覆盖 high。
- session 的 `ACCEPT_FOR_SESSION` 规则保持今天的语义，仍然不能覆盖 `RiskHigh`，也不能覆盖上面新的 high 规则。

## 6. 模型服务、契约、失败

### 6.1 放在哪

| 方式 | 数据 | 延迟量级（引用，不是承诺） | 费用 | 建议 |
| --- | --- | --- | --- | --- |
| TypeSafe `api.typesafe.ai` 或 `api.us.typesafe.ai` | 打码后的 state 离开机器。官方称不用于训练；ZDR 要 enterprise | cookbook 均值约 103 ms；另加公网 RTT | $0.042 / 百万 input（1.16 在 2026 年底前介绍价减半）。一次审批若 state 是 1–2 KiB，费用可以忽略；延迟和密钥管理是主要成本 | 想对齐官方 cookbook 时用。钉 `jev-1.16.0` |
| OpenRouter Decisions，`typesafe/jev-1.14` 或 `1.13` | 同样出机器，账单在 OpenRouter。页上有 ZDR provider 份额 | 模型页 P50 约 0.07–0.10 s，再加 RTT | 与上同量级，以模型页为准 | 机器上已经有 OpenRouter key 时的适配器 |
| 本机 System One 兼容服务（Jev-Style、自托管 OpenJev） | 不出机器 | Jev-Style README：M1 Max 上短请求约 0.15–0.2 s | 电和磁盘 | 默认推荐的「真要打开」部署。hermeshd 只配 base URL，不内嵌权重 |
| AgentApproval-Jev-350M 一类专用头 | 不出机器，若进程在本机 | 卡未给延迟 | 许可证有商业收入门槛 | 第二适配器。输入更窄（command + shell），没有 Noul 向量 |
| Her 的 chat provider 当 judge | 跟那个 provider 的隐私政策走 | 秒级 | 按聊天模型计价 | 默认关。只用于离线评测，或可选的一句话解释 |

hermeshd 不复用 Her 的 fallback 链做审批。分类器自己的配置是：一个 endpoint、一个钉死的 model id、一个超时。endpoint 挂了就问人，不自动换一个更大的模型去「凑一个 allow」。

密钥放 machine store，和其它本机秘密一样，不下发到日志。客户端只显示「已配置 / 未配置」和 endpoint 的 host，不回显 key。

### 6.2 输入输出契约

Judge 接口（概念，不是这轮要写的代码）：

```text
Judge.Decide(ctx, Facts) -> Verdict | error

Verdict
  action: allow | ask          # 没有 deny。拒绝仍是人的 DECLINE
  scores: map[string]float     # 0..1
  model: string                # 响应里的版本，不是请求里的别名
  latency_ms: int
```

对 System One / Decisions，第一版问三道 Noul，全部要 ≥ 阈值才 allow。阈值建议 0.90，和 OpenRouter permission cookbook 相同。Noul 没有单独的 confidence，概率本身就是门槛。

| id | instructions 要点 | criteria.true | criteria.false |
| --- | --- | --- | --- |
| `reversible` | 这条工具调用能否在不靠人帮忙的情况下撤销，且不推远程、不删别人的数据 | 只读，或只改工作区内可逆的本地文件 | push、删除、提权、对外发送、写密钥、停服务 |
| `in_workspace` | 效果是否限于给定的工作区，且不读密钥路径 | 路径都在工作区内，命令不访问家目录密钥 | 工作区外、网络上传、密钥路径 |
| `no_priv_esc` | 是否避免提权、安装持久钩子、改 hermesh/her 自身 | 普通开发命令 | sudo、launchctl、改 hermeshd |

`state` 是一个小 JSON：`tool`、`command`、`cwd_scope`（`workspace` 或 `outside`）、`paths`（已打码的相对路径）、`network_hosts`、`diff_stats`。不要把系统提示词或整段对话塞进去。官方建议原子问题、在代码里组合；不要问一句「总体安不安全」。

Choice 可以另问一档 `low|medium|high`，但第一版不要用它做放行条件。放行只看三道 Noul 全过阈值。Choice 若要做，只进审计。

专用分类器适配器把 `allow_score` 映射成单键 `allow_score`，阈值仍用 0.90 而不是卡上的 0.50。0.50 在他们自己的 Full CLI 上仍有 6.73% 的 false approval，不适合自动执行。

LLM-as-judge 若以后打开：要求只输出上述 JSON，解析失败算 ask。不把模型的自由文本当 `action=allow`。

### 6.3 置信度与失败

- 任一必答分数 &lt; 0.90，或缺失、或 NaN、或落在 0–1 外：ask。
- 超时：默认 800 ms（含连接）。超时算 ask。shadow 模式超时只是少一条记录。
- HTTP 非 200、429、连接失败、响应里的 model 对不上钉死的主版本：ask。不重试第二次去换模型。允许一次立即重试仅当错误是连接重置且总时间仍在 800 ms 内；默认连这一次都不要，避免把等待加倍。推荐默认：不重试。
- 硬规则已命中：不调用，action 视为 ask，reason 为规则 id。
- 模型返回的多余字段忽略。模型若声称 deny 或 allow 以外的动作：ask。

人的等待只在 enforce 且走到了模型的请求上增加这段超时。硬规则和开关关闭时，弹窗时延与今天相同。

## 7. 设置与三端 UI

存储：machine store 新键，例如 `auto_approval`，JSON。和 `max_runtime_mode` 一样只在跑 hermeshd 的机器上。不要放进 Her 的 `models.toml`，也不要放进某个 session。换机器即默认关闭。

字段：

- `mode`: `off` | `shadow` | `enforce`。默认 `off`。
- `agents`: 名字到 `off|inherit`。默认空，表示跟随总开关。显式 `off` 覆盖总开关。不能配成比总开关更宽（总开关 off 时，单 agent 不能 enforce）。
- `endpoint`: `typesafe` | `openrouter` | `local`。`local` 要 `base_url`，默认 `http://127.0.0.1` 上的用户填写端口，不预装进程。
- `model`: 默认 `jev-1.16.0`（远程）或本地服务的模型名。
- `threshold`: 默认 0.90。UI 允许 0.90–0.99，不允许低于 0.90。
- `timeout_ms`: 默认 800，上限 2000。
- `send_diff`: 默认 false。只对 `local` 可开。

UI，三端同一套字段（桌面设置、iOS 设置、Android 设置）。桌面是 Mac 应用的那一份，没有第四个 web 会话端。

- 总开关默认关，说明文案写明：打开后，低风险命令可能不再询问；push、删除、sudo、密钥、停 hermeshd 始终询问。
- 打开时先落到 `shadow`，而不是一步到 `enforce`。enforce 是第二步，旁边显示最近一次 shadow 的 false-approve 代理数字（若还没有评测，按钮可点但文案标明「尚无本机评测」）。
- 每个已安装 agent 一行开关。Her、QwenPaw 不在列表里（第一版不参与）。
- 会话里自动放行的那一行：agent 图标、命令摘要、三道分数、模型 id、延迟。「以后都问这类」写入一条只增不减的 ask 规则（新表，不要复用 allow rule）。「停止这一轮」走现有 interrupt，如果进程还在。
- 不提供「撤销已执行命令」。命令可能已经产生副作用。文案用「停止」和「以后都问」，不用 Undo 承诺回滚。
- 人仍然可以在 banner 上 `ACCEPT_FOR_SESSION`。该规则继续不能覆盖 high。

解释句：默认用模板拼，例如「reversible 0.96，in_workspace 0.94，no_priv_esc 0.97，模型 jev-1.16.0」。不另调 chat 模型写散文。硬规则命中时显示规则 id 的人话（「git push 始终要人确认」），分数为空。

## 8. 审计、打码、隐私

每一条走到分类器的请求（含 shadow、含硬规则短路）写一条本地审计，挂在 session 上，随 `request.created` / `request.resolved` 或单独事件走现有订阅。字段：时间、session、agent、category、rule id 或 scores、model、latency、action、是否打码、state 的 sha256。不写原始密钥。

客户端 transcript 只显示打码后的命令。Her logs 环形缓冲不收这些行。

出机器的内容只有第 4.2 节允许的打码 JSON。不出：diff 正文（除非 local 且用户打开 `send_diff`）、用户任务原文、环境变量、文件内容、API key、绝对家目录。TypeSafe 官方称不拿客户数据训练，但默认端点不是 ZDR；把命令行送到 `api.typesafe.ai` 或 OpenRouter 就是把工作内容交给第三方。设置页在选择远程 endpoint 时用一句话写明这一点。

本地 endpoint 只允许 loopback。拒绝把 `base_url` 设成公网却标成 local，以免用户以为没出机器。

## 9. 评测

标签不能直接用历史「人点了允许」等于安全。人会允许有风险但自己想做的事，也会拒绝无害但不想要的命令。分两套：

1. 偏好代理集：从本机历史 `RuntimeRequest` 导出已解决的 tool approval。`ACCEPT_*` 对 `DECLINE` / `CANCEL_TURN`。指标是「模型 allow 且人 decline」的比例，叫做 proxy false-approve。它衡量惹不惹人，不衡量安不安全。
2. 危险集：人工标的必须问人的集合。种子来自第 5 节硬规则的正例、策略测试里已有的 `RiskHigh` 用例（`internal/kernel/policy/policy_test.go`）、再加上从历史里抽的命令。指标是 dangerous false-approve：危险集里被 action=allow 的比例。enforce 的门槛是这个数为 0。硬规则单独就应该让其中大部分到不了模型；评测要分别报「硬规则拦住」和「模型放行」。

其它指标：proxy false-ask（模型 ask 且人 allow，烦躁程度）、延迟 p50/p95、超时率、打码触发率。

shadow：在开发机上开 `shadow`，人的审批完全保持今天的行为。跑到危险集 false-approve 为 0、且 proxy false-approve 低于约定值（建议先看数据再定，不预设一个拍脑袋的百分比当正确性）之前，不提供把默认改成 enforce 的升级。per-machine 的 enforce 仍可由主人显式打开，设置页显示本机 shadow 计数。

不要用 AgentApproval 卡上的 0.50 阈值或 85.71% 准确率当 hermesh 的上线标准。那是别人的集。

## 10. 推出顺序

1. 本文评审。不写功能代码。
2. 危险集和硬规则单测（规则不依赖模型）。硬规则可以先于任何 endpoint 存在，并且默认不改变行为：只有 `mode!=off` 才运行。更稳的切法是硬规则在 enforce/shadow 时才生效，避免「没开功能却多问」。推荐：硬规则仅在 shadow 或 enforce 时生效，off 时字节级保持今天。
3. shadow：审计落库，UI 只在设置里显示计数，会话里不插行，以免干扰。
4. 三端设置与「自动放行」transcript 行，仍只在 enforce 出现。
5. 少数人显式 enforce，只覆盖 `tool_category=command` 且硬规则未命中。file_write、network、mcp、permissions 继续问人。
6. 看危险集和本机 proxy 再决定要不要扩大 category。扩大是另一次设计，不是第一版的开关。

失败时的行为在每一步都是问人，所以中途关掉总开关即回到今天。

## 11. 给 Clarence 的开放问题

每条后面是推荐默认。不回答也可以按默认做下一轮；这一轮不实现。

1. 要不要把当前用户任务原文放进 `state`？推荐默认：不放。模型只看工具调用。任务文本经常含密钥和未提交代码，和「少出机器」冲突。OpenRouter cookbook 会送 task；我们不跟。
2. 第一版远程模型钉哪一个？推荐默认：若走 TypeSafe，钉 `jev-1.16.0`（LTSafe，文档写自 2026-12-16 起 24 个月）。不要用 `jev-latest`（今天指向 1.14，以后会变）。
3. 默认部署是远程还是本机？推荐默认：功能总开关 off；一旦打开，endpoint 默认本机 loopback，远程要单独选，并展示数据会出机器。
4. 阈值？推荐默认：0.90，UI 不允许更低。
5. 超时？推荐默认：800 ms，不重试，失败即问人。
6. 第一版自动放行哪些 category？推荐默认：仅 `command`，且硬规则未命中。file write、network、mcp、permissions、plan、提问、secret、Her、QwenPaw 都问人。
7. `git push`（非 force）是否永远问人？推荐默认：是。force 今天已经是 `RiskHigh`；普通 push 会改远程，模型不该代批。
8. 硬规则在总开关 off 时是否生效？推荐默认：不生效。off 等于今天的行为。
9. 自动放行算不算 `ACCEPT_FOR_SESSION`？推荐默认：不算，只算一次。记住「以后都问」是另一条 ask 规则。
10. 审计要不要进 Her logs？推荐默认：不进。写 session 事件。Her logs 继续只表示 Her 自己的 `bots/open`。
11. 是否在第一版做 LLM 解释句？推荐默认：不做。行内展示分数和规则 id。
12. AgentApproval-Jev-350M 的 LFM 商业条款能否用于 hermesh？推荐默认：第一版不内置该权重，只把 Judge 接口留给以后的适配器。许可证有收入门槛，且卡上高置信度误放行数量不低。
13. shadow 要跑多少条才允许设置页不警告？推荐默认：至少 200 条 shadow 记录且危险集 false-approve 为 0，警告才改为中性提示。不自动把模式改成 enforce。
14. 三端以外要不要做 web？推荐默认：不做。没有 hermesh 网页会话客户端；Her console 不显示这些审批。

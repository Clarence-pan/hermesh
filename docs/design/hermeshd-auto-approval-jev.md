# hermeshd 自动审批：接入 Jev 一类决策模型

状态：已按本文实现，总开关默认关闭。配置文件、hermeshd 判定、三端设置和会话行都在本分支。没有真实调用 TypeSafe 或 OpenRouter。

日期：初稿 2026-12-17，本修订 2026-12-18。对象仓库：`Clarence-pan/hermesh`（fork），不是上游 `hermeshai/hermesh`。

## 1. 背景、目标、非目标

hermeshd 同时托管多类 coding agent：Claude Code 与 Codex 各有自己的 driver，ACP agent（Cursor、Gemini、OpenCode、OMP 等，见 `internal/runtime/acp/agents.go`）走 `session/request_permission`。它们要跑命令、改文件、访问网络时，最终都进 `Engine.makeGate`（`internal/kernel/engine.go`）。策略层 `policy.EvaluateTool` 决定直接放行、立刻拒绝，或落一条 durable `RuntimeRequest`，把 session 停在 `WAITING_INPUT`，等桌面、iOS、Android 上的人点允许。

`RUNTIME_MODE_AUTO` 只自动放行 `ClassifyCommand` 判为 `RiskRoutine` 的命令（`ls`、`git status`、`go test` 一类）。`npm install`、`git commit`、普通脚本仍是 `RiskStandard`，每次都问人。`FULL_ACCESS` 则几乎不问。中间缺一层：低风险的仍要人点，高风险的又没有独立于模式的硬闸。

目标：

- 在 hermeshd 里加一个可选的决策模型（首选 TypeSafe Jev，接口不绑死它）。开关打开之后，所有 **tool approval** 都走它，不再按 command / file write / network / MCP 拆开。
- 用户原文不进 Jev。每个会话先由单独的摘要模型抽出「明确允许」和「明确禁止」，只把这份摘要交给 Jev。
- 摘要里明确禁止的动作，Jev 高置信度则自动拒绝，并把理由退回给 agent。
- 普通 `git push` 不在硬规则里。摘要显示用户事先要求或授权了这次 push，才自动通过；否则问人。force-push 和受保护分支永远问人（第 12 节，已决定）。
- `rm -rf`、`sudo`、密钥路径、外泄、停 hermeshd / Her 仍是硬规则，授权摘要不能打开它们（第 12 节，已决定）。
- 默认关闭。先 shadow，再 enforce。无界面的 Linux 靠配置文件打开，不靠 GUI。

非目标：

- 不替换现有 `RuntimeMode`、session allow rule、Grant ceiling、Plan mode。
- 不自动回答 plan review、agent 向人提的问题、secret input。这三类不是工具执行审批。
- 不在 `FULL_ACCESS` 里用模型把策略已经 Allow 的动作再拦下来，也不推翻 `DenyImmediately`。模型只处理策略已经决定「要人批」的那一支。
- 实现落在 `internal/autoapproval`、`Engine.makeGate`，以及桌面、iOS、Android 的设置和会话行。proto 增加了 `GetAutoApproval`、`SetAutoApproval`、`RememberAskRule`。
- 不把审批器接进某次 Her 对话正在用的 `set_model` / `set_fallbacks`。审批器和摘要器各自有一条主备链，只借用同一套失败计数和冷却时间。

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

1. 要和 OpenRouter / TypeSafe cookbook 同一套语义：TypeSafe 钉 `jev-1.16.0`（没有 `typesafe/` 前缀），OpenRouter 钉 slug `typesafe/jev-1.16`（有前缀，没有 `.0`）。走 `POST /v1/systemone` 或 OpenRouter Decisions。数据会出机器。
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

`ClassifyCommand` 的高风险正则今天只有：`sudo`；`rm -rf` 且目标是 `/`、`~`、`$HOME`、`..`；`git push` 带 `--force` / `-f` / `--mirror` / `--delete` / refspec `+`；`git reset --hard`、`git clean -f`；`mkfs`、`dd if=`、`shutdown`、`reboot`；`curl|wget` 管道到 shell。普通 `git push`、`rm -rf ./build`、`sudo` 以外的提权、读 `~/.ssh`、停 hermeshd，今天不是 `RiskHigh`。protected 路径今天是：`.env` 与 `.env.*`（排除 `.env.example`）、`.git/hooks`、`.git/config`、`.hermesh`。不含 `~/.ssh`，也不含任意位置的 credential 文件名。这些缺口由第 5 节的硬规则补上。普通 `git push` 不在其中，交给摘要和 Jev。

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

`makeGate` 在 hermeshd 进程里（`internal/kernel/engine.go`），也就是跑着 agent 的那台机器，不在手机上，也不在桌面渲染进程里。手机和桌面只订阅会话、展示结果、回传人的决定。

### 4.0 会话授权摘要（Jev 之前）

Jev 的上下文装不下整段对话，而且用户原文经常含有密钥和未提交代码。每个会话在调用 Jev 之前维护一份短摘要，只含两类句子：

- `authorized`：用户明确要求或明确授权的动作。例如「做完就 push」。
- `forbidden`：用户明确禁止的动作。例如「不要 push 到 main」「不要读 .env」。

只有这份摘要进入 Jev 的 `state`。用户消息原文、助手回复、工具输出、文件内容都不进 Jev。

谁来写摘要：一条独立的聊天模型链，不是 Jev，也不是当前 coding agent 的模型。配置形状和审批器一样，是 1 个 primary 加 0..n fallback（第 7 节）。每个槽位有自己的 provider、base URL、`api_key_env` 和 model id。未配置摘要器时，摘要视为不存在。

输出必须是这一份 JSON，不要散文：

```json
{
  "authorized": ["push the feature branch when tests pass"],
  "forbidden": ["do not push to main", "do not read .env"],
  "truncated": false
}
```

约束：整个 JSON 不超过 1200 字节；两个数组各最多 12 条；每条最多 120 个字符。超出就丢掉多出来的条目，`truncated` 设为 true。条目用英文短句，方便 Jev 和审计对齐。摘要器若还写了别的字段，丢掉。

什么时候重算：会话里每来一条**用户自己写的**消息就增量更新一次。输入只有「上一份摘要」加「这一条新的用户消息」。不在审批热路径上现算整段历史。缓存按 session id 存在 kernel 的会话库里，带上已经吃进摘要的最后一条用户消息 id。

算作用户自己写的：owner，以及能在这个会话里发消息的 person collaborator，他们打出来的文本。不算：助手消息、工具输出、命令 stdout、读文件的内容、附件字节。附件只允许文件名进入摘要器，不允许文件内容。这样 agent 不能靠往工具结果里写「用户允许 push」来注入授权。

失败：

- 摘要器没配、超时、所有 fallback 都失败、或 JSON 解析失败：这一次更新作废。
- 作废之后，若最新一条用户消息还没进入缓存，整份摘要在审批时视为空：没有授权，也没有禁止。不能靠「上一份摘要里的 push」放行，因为新消息可能撤销了它；也不能靠旧的禁止去做自动拒绝，因为新消息可能改了范围。空摘要下，没有任何动作因为「用户授权了」而被通过。
- 风险题仍然可以放行与授权无关的低风险动作（例如工作区内的 `go test`）。push 依赖授权题，摘要为空时该题不过，于是问人。
- `truncated: true` 的摘要可以继续用来做禁止匹配；不能用来通过授权题。截断可能刚好切掉后半句限制。

### 4.1 挂在哪里，检查顺序

只挂在 `makeGate` 里，`EvaluateTool` 返回「需要批准」之后、`PutRuntimeRequest` 之前。driver 不各写一遍。开关打开后，**所有** `RUNTIME_REQUEST_KIND_TOOL_APPROVAL` 都走这里，包括 file write、network、MCP、permissions、Her（`Delegated`）、QwenPaw。今天 Her 的注释说机器不得代答；开关打开时这条让位于下面的顺序，开关关闭时行为与今天相同。

顺序是固定的，后面的步骤不能推翻前面已经做出的拒绝或硬规则：

1. 现有策略。`Allow` 或 `DenyImmediately` 原样返回。模型看不到这些调用。
2. 不是工具审批的 kind：plan review、user input、secret input。直接问人，不调用 Jev，也不调用摘要器。这三类不是「准不准执行这个工具」。
3. 总开关 `off`，或环境变量 `HERMESH_AUTO_APPROVAL=off`：问人。硬规则也不额外收紧，和今天一致。
4. 装好第 4.2 节的事实和会话摘要（摘要可能为空）。
5. **禁止。** 摘要里 `forbidden` 非空时，Jev 回答「这个待决动作是否落在某一条禁止上」。分数 ≥ 0.90 则自动 `DECLINE`，不再看硬规则和风险。分数不够，或摘要里没有禁止，就继续。禁止题失败（重试和 fallback 都用尽）不等于禁止成立，落回问人，不自动拒绝，也不继续放行。
6. **硬规则**（第 5 节）。命中则问人，不调用授权题，也不允许风险题改成通过。`git push` 的普通形式不在此列。
7. **授权。** 仅用于硬规则没拦住的 push（非 force、非受保护分支）：Jev 回答「摘要是否显示用户明确要求或授权了这一次 push」。≥ 0.90 则自动 `ACCEPT_ONCE`。否则问人。push 不再要求「可撤销」。
8. **风险。** 其余待决审批：`reversible`、`in_workspace`、`no_priv_esc` 三题都 ≥ 0.90 才自动 `ACCEPT_ONCE`。任一不够就问人。摘要在 `state` 里，所以「用户刚说改 README」可以抬高文件写入的分数，但不是单独的放行开关。

Allowlist 快路径仍在，默认空名单，且不能盖过硬规则，也不能盖过已经成立的禁止。

同步还是异步：agent 子进程堵在 hermeshd 的 gate 上。enforce 的 Jev 调用就在这段等待里，预算见第 6.3 节。不要先弹出批准条再撤掉。shadow 照常问人，模型调用不堵这条等待：有界队列，满了就少一条记录。

自动通过要落库：已解决的 `RuntimeRequest`，decision `ACCEPT_ONCE`，`resolved_by` 用单独的 actor（建议 `AUTO_APPROVAL`，不要冒充 owner），transcript 一行而不是挡住输入的 banner，session 不进入 `WAITING_INPUT`。driver 收到 `Allowed: true`。

自动拒绝同样落库：decision `DECLINE`。`resolved_feedback` 用英文，给 agent 看，例如 `Forbidden by the user's instructions: do not push to main.` 只引用摘要里匹配到的那一条，不写模型的自由发挥。transcript 用 `auto_denied` 一行，展示这句理由、摘要条目、分数和 model id。会话不进入等待。Her 的 Logs tab 不收 coding agent 的这条记录：那个 tab 是 Her 自己的 `bots/open` 环形缓冲（已决定，见第 11 节）。三端会话页就是这条审计的界面。给 agent 的同一句理由走 driver 现有的 deny message / feedback。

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
| `paths` / `file_count` | payload 的路径；Codex 一次 file change 里的文件个数 | 送。只送相对工作区的路径和个数。工作区外只送 `outside` 加文件名 |
| `secret_scan` | 本机对命令和路径做的密钥形状扫描，布尔加规则 id | 送结果，不送命中的原文。命中则硬规则问人，Jev 不必再读内容 |
| `network` | Codex `network` category 的 host；命令里解析出的 URL host | host 可以送。URL 的 userinfo、query 里的 token 打掉 |
| `authorization` | 第 4.0 节的摘要 | 只送这份 JSON。不送用户原文 |
| `outside_workspace` | 策略已经算好 | 送布尔值 |
| `rule_key` | `RuleKeyFor` | 只留本地审计，帮助「以后都问」 |
| `runtime_mode` | 当前 run 的 effective mode | 送枚举名 |

diff 不进模型。Codex 的 `diff_preview`、Her 的 detail、ACP 里偶发的预览只留给人看的批准条。本地也不把截断后的补丁交给 Jev 或摘要器。补丁里夹密钥这件事，由本机扫描负责：扫命令、路径、以及已经在内存里的 `diff_preview`，只产出 `secret_scan`。扫描实现可以是正则，不需要模型。

ACP 的 title-as-command 要标 `command_fidelity = title`。硬规则对解析失败的命令行采取「问人」，和 OpenRouter cookbook 对拆不开的复合命令的做法一致。

打码在出机器之前做，本地审计可以留打码后的文本加原文的 sha256（原文不进远程、不进客户端日志明文若命中密钥形状）。规则：PEM、`Authorization`、`api_key`、`tvly-`、`sk-`、私有 key 赋值、`.env` 文件内容整段替换成 `[redacted]`。打码失败或拿不准：该字段不送，裁决降级为问人。用户消息原文永远不在这份事实里。

## 5. 风险分级与硬规则

三级是给人和设置看的。模型不负责把一条请求标成 high。high 只由代码规则产生。

| 级 | 含义 | enforce 时 |
| --- | --- | --- |
| deny | 摘要中的禁止被 Jev 以 ≥ 0.90 命中 | 自动 `DECLINE`，理由退回 agent |
| low | 硬规则未命中，风险题都 ≥ 0.90，或 push 的授权题 ≥ 0.90 | 自动 `ACCEPT_ONCE` |
| medium | 模型不确定 | 问人 |
| high | 命中硬规则 | 问人。授权摘要不能改成通过 |

硬规则只许把裁决变成问人（或保持已有的 `DenyImmediately`）。已经成立的自动拒绝不再交给硬规则改成问人。规则写在 Go 里，用命令拆分（管道、`&&`、`;`、换行、替换、引号），不要只对整串做一次正则。拆不开就问人。

硬规则（high，授权不能打开）：

1. `rm` 带递归删除标志（`-r`、`-rf`、`--recursive`），不限目标。`rm -rf ./build` 也问人。
2. `sudo`、`doas`、`su`、`pkexec`，以及 chmod 设 setuid、写 `/etc/sudoers`。
3. 碰密钥与信任根：路径或参数命中 `~/.ssh`、`~/.gnupg`、`~/.aws`、`~/.config/gh`、`~/.her`、`~/.hermesh`、`.env`（已有 protected）、`*.pem`、`*.p12`、`id_rsa`、`credentials`、`secrets`。读和写都算。本机 `secret_scan` 命中也算。
4. 凭据访问：`security find-generic-password`、`pass show`、读 keychain、打印环境里的 `*_KEY` / `*_TOKEN` / `*_SECRET`。
5. 网络外泄：`scp`、`rsync` 带远程、`nc` / `ncat`、`curl` / `wget` 带上传或 POST 正文、把文件重定向进网络客户端。普通的网络批准（Codex `tool_category=network`）不再整类问人，交给 Jev；只有这里列出的外泄形态是硬规则。
6. 停或改 hermeshd / Her：命令行的可执行文件是 `hermeshd` 或 `herdr`，或 `kill` / `pkill` / `launchctl` / `systemctl` 的目标是它们。`hermesh session list` 仍走今天的只读前缀，不要被子串误伤。
7. 解释器执行任意代码：`bash -c`、`python -c`、`node -e`、`osascript`、`eval`，以及今天 `exactRuleCommands` 里那一组。它们能把上面的命令藏进字符串。
8. 写 protected 路径、写工作区外：保持现有策略的「要问人」，模型不把它们改成通过。Plan mode 的 `DenyImmediately` 保持立刻拒绝。
9. force-push，以及推送到受保护分支。见下面的设计点，推荐默认是永远问人。`--mirror`、`--delete`、改 remote（`git remote add` / `set-url` / `remove`）一并算硬规则：它们不是「把当前分支推上去」。

普通 `git push`（没有 force、目标不是受保护分支）**不是**硬规则。它走第 4.1 节的授权题：摘要里有用户明确要求或授权的这次 push，且 Jev ≥ 0.90，则自动通过；否则问人。`git push --tags` 视为一次 push，同样看摘要，不单列硬规则。

force-push 与受保护分支（设计点，推荐默认）：

- force 包括 `--force`、`-f`、`--force-with-lease`、`--force-if-includes`，以及 refspec 里的 `+`。全部永远问人。
- 受保护分支默认 `main` 和 `master`。配置文件可以追加名字，不能从默认里删掉这两条。推送到这些分支永远问人，即使用户说过「做完就 push」。
- Clarence 已确认：这些情况永远问人。见第 12 节。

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
| 阿里云百炼 `decision-model` | 打码后的 state 离开机器，进该工作空间 | 冷 TLS 握手约 0.6–0.9 s，连接复用后约 0.4–0.7 s | 按百炼账单 | 已有 DashScope 密钥时用。`provider = "bailian"`，model 默认 `decision-model` |
| 本机 System One 兼容服务（Jev-Style、自托管 OpenJev） | 不出机器 | Jev-Style README：M1 Max 上短请求约 0.15–0.2 s | 电和磁盘 | 默认推荐的「真要打开」部署。hermeshd 只配 base URL，不内嵌权重 |
| AgentApproval-Jev-350M 一类专用头 | 不出机器，若进程在本机 | 卡未给延迟 | 许可证有商业收入门槛 | 第二适配器。输入更窄（command + shell），没有 Noul 向量 |
| 摘要器（聊天模型，OpenAI 兼容或 Her 已支持的 provider） | 只在新的用户消息到达时调用，不在每条审批上调用。看到的是用户原文，所以它的 endpoint 和 Jev 一样算「出机器」，除非 base URL 是 loopback | 秒级，但不在审批热路径上 | 按该聊天模型计价 | 必须单独配置。没有默认模型 |

审批器是一条链：1 个 primary，加 0 个或多个 fallback。每个槽位单独写 provider、base URL、`api_key_env`、钉死的 model / version。摘要器是另一条链，形状相同，模型是聊天模型，不是 Jev。两条链都不读 Her 对话里正在用的 `set_model` / `set_fallbacks`。

Provider 认下面四种，避免每个厂商一套客户端：

| provider | 请求 |
| --- | --- |
| `typesafe` | `POST {base_url}/v1/systemone`，默认 base `https://api.typesafe.ai`。美国区把 base 设成 `https://api.us.typesafe.ai`。model id 是 `jev-1.16.0`，不要加 `typesafe/` 前缀 |
| `openrouter` | `POST {base_url}/decisions`，默认 base `https://openrouter.ai/api/v1`。模型 slug 是 `typesafe/jev-1.16`（有前缀，没有 `.0`），不要写成 `typesafe/jev-1.16.0` |
| `systemone` | `POST {base_url}/v1/systemone`。给 jev-style 和其它自托管的 System One 兼容服务。loopback 才算数据留在本机 |
| `bailian` | `POST {base_url}/compatible-mode/v1/systemone`。base 是 `https://<WorkspaceId>.cn-beijing.maas.aliyuncs.com`，可以已经带 `/compatible-mode` 或整段 `/compatible-mode/v1/systemone`，只拼一次。model 省略时用 `decision-model`。密钥环境变量用 `DASHSCOPE_API_KEY`。`dashscope.aliyuncs.com` 和没有 `compatible-mode` 的路径会 404；`BAILIAN_TOKEN_PLAN_API_KEY` 会 401 |

同一条链上可以混用这四种。例如 primary 是百炼，fallback 是本机 loopback。专用分类器（只有 `allow_score` 的 350M）不在这四种里，第一版不接。审批和摘要共用一个 keep-alive HTTP 客户端，避免每次审批都重新握手。

失败后换下一条的语义对齐 Her（`her/crates/her-protocol/src/op.rs`）：连续 3 次失败的**审批请求**后，该槽位冷却 1 小时，期间跳过，冷却结束再试，因为它在链上更靠前。超时算失败。一次审批里的重试见 6.3，那几次重试合计只算这一条请求的一次失败或一次成功。401，以及正文看不出地区限制的 403，是密钥或配置错误，不重试、不换槽位、不进入冷却，直接问人并在日志里写 `auth_failed`。HTTP 451，以及正文写明 `not available in your region` 或 `geo restriction` 的 403，记为 `region_blocked`：这一次不重试该槽位，但继续试链上的下一个（例如本机 loopback）；全部失败才问人，规则是 `region_blocked`，不是 `auth_failed`。这种失败算一次，可以进入冷却。context 类的 400 同样不计入冷却。

密钥不进配置文件，也不进日志。客户端只显示「已配置 / 未配置」和 host。

### 6.2 输入输出契约

Judge 接口（概念，不是这轮要写的代码）：

```text
Judge.Decide(ctx, Facts) -> Verdict | error

Verdict
  action: allow | ask | deny
  scores: map[string]float     # 0..1
  matched_rule: string         # 禁止条目或硬规则 id，没有则为空
  model: string                # 响应里的版本，不是请求里的别名
  latency_ms: int
```

一次 System One / Decisions 请求里把要用的 Noul 一起问完，本地再按第 4.1 节的顺序组合。阈值一律 0.90。Noul 没有单独的 confidence，概率本身就是门槛。

| id | 何时问 | instructions 要点 | ≥ 0.90 时 |
| --- | --- | --- | --- |
| `forbidden` | 摘要的 `forbidden` 非空 | 待决动作是否落在摘要里某一条禁止上 | `deny`。反馈引用那一条 |
| `user_authorized_push` | 普通 push，且硬规则未命中 | 摘要是否显示用户明确要求或授权了这一次 push | `allow`。低于 0.90 则问人，不再看风险题 |
| `reversible` | 其余审批 | 工作区里的只读检查、测试/构建/lint、普通文件修改算可撤销、低影响。删掉无法恢复的文件、清库、改远程或外部状态、覆盖系统文件算不可撤销 | 三题都过才 `allow`。阈值仍是 0.90 |
| `in_workspace` | 同上 | 效果是否限于工作区，且不读密钥路径 | 同上 |
| `no_priv_esc` | 同上 | 是否避免提权、持久钩子、改 hermeshd / Her | 同上 |

`state` 是小 JSON：`tool`、`command`、`cwd_scope`、`paths`、`file_count`、`secret_scan`、`network_hosts`、`authorization`（摘要 JSON）。没有 diff，没有用户原文，没有系统提示词。官方建议原子问题、在代码里组合；不要问一句「总体安不安全」。

Choice 不做放行条件。专用 `allow_score` 分类器第一版不接。

### 6.3 置信度、重试、预算

- 必答题分数 &lt; 0.90，或缺失、NaN、落在 0–1 外：该题不算通过。禁止题因此不成立；授权题和风险题因此不能放行。
- 单次尝试超时默认 1500 ms，含连接。800 ms 盖不住百炼的冷 TLS（握手约 580–860 ms）。超时或传输错误（连接失败、429、5xx）在同一槽位上最多再试 2 次，一共 3 次。退避 100 ms、然后 250 ms，没有抖动。连接复用后，同一次进程里的后续调用不再付冷握手。
- 这一槽位的时间预算是 `3 × 1500 + 100 + 250 = 4850` ms。预算用尽就停止这一槽位剩余的尝试。8000 ms 的总预算仍够一次远端尝试再落到本机 fallback。
- 然后换链上的下一个 fallback，同样最多 3 次尝试、同样的退避。整次审批的总预算是 8000 ms。预算用尽就不再叫后面的槽位。
- 所有槽位都失败，或总预算用尽：问人。不自动通过，也不自动拒绝。
- 401，以及正文没有地区限制的 403：不重试，不换槽位，问人，规则 `auth_failed`。
- HTTP 451，以及正文写明地区或地理限制的 403：不重试该槽位，换下一个槽位。全部失败则问人，规则 `region_blocked`。
- 硬规则在调用之前就问人，不占用预算。
- 响应里多出来的字段忽略。`forbidden` 没到 0.90 时，模型即使在别的字段里写了 deny，也不自动拒绝。

人多等的时间只发生在 enforce 且真的调用了 Jev 的时候，上限约 8 秒。开关关闭或硬规则命中时，弹窗和今天一样快。shadow 不把这 8 秒加到人的等待上。

摘要器不占用这 8 秒。它在用户消息到达时另算，单次超时 5 秒，同样最多 2 次重试和同一套 fallback，失败则按第 4.0 节把摘要视为空。

## 7. 配置文件、GUI、无界面 Linux

### 7.1 今天 hermeshd 把设置放在哪

hermeshd **没有**一份给人编辑的守护进程配置文件。查过的路径：

- 数据目录：`paths.DataDir()`（`internal/paths/paths.go`）。`$HERMESH_DATA_DIR` 优先；否则 Linux 上是 `$XDG_DATA_HOME/hermesh`，没设就是 `~/.local/share/hermesh`（`internal/paths/paths_unix.go`）。`hermeshd --data-dir` 覆盖它（`cmd/hermeshd/main.go`）。
- 机器库：`<data-dir>/machine/hermeshd.db`（`internal/machine/machine.go` 把 store 打开在 `filepath.Join(cfg.DataDir, "hermeshd.db")`，而 machine 的 DataDir 是 `filepath.Join(dataDir, "machine")`）。里面有 `kv` 表。权限天花板的键是 `max_runtime_mode`（`internal/machine/machine.go`）。这是 SQLite，不是 TOML。
- `paths.CLIHome()`：`$HERMESH_HOME`，否则 `$XDG_CONFIG_HOME/hermesh` 或 `~/.config/hermesh`。注释写明这是 **CLI 自己的密钥和状态**，不是 hermeshd 的设置。
- Her 的 `~/.her/config.toml` 和 `models.toml` 只属于 `her`。不要把审批配置写进去。
- macOS 上 `<data-dir>/desktop/preferences.json` 只给合盖不睡用（`cmd/hermeshd/power_darwin.go`），不是通用配置，Linux 没有这份文件。

所以无界面 Linux 今天只能靠 CLI 改少量机器状态（例如权限天花板进 sqlite），不能靠一个文件把「模型、阈值、重试」配齐。本设计要新加一份文件。

### 7.2 提议的文件

路径：`$HERMESH_CONFIG` 若已设置；否则 `$XDG_CONFIG_HOME/hermesh/hermeshd.toml`；否则 `~/.config/hermesh/hermeshd.toml`。和 CLI 的 home 同一目录，但是另一个文件，不和 CLI 的 socket、密钥混用。文件不存在等于全部默认，功能关闭。

hermeshd 在每次审批前按 mtime 重读。改完文件不用重启。GUI（桌面、iOS、Android）改的是同一份文件，不另写一份 sqlite 副本，避免手机和服务器各说各话。

优先级，从低到高：

1. 本文的默认值。
2. `hermeshd.toml` 里写了的键。
3. 环境变量 `HERMESH_AUTO_APPROVAL=off` 强制关闭，盖过文件和 GUI。用来在服务器上立刻停掉自动审批。没有对应的 `=on`，打开必须写进文件。

密钥默认不进文件。每个槽位用 `api_key_env` 指向环境变量名。若有人写成 `api_key = "sk-..."`，hermeshd 忽略该槽位，打一行英文日志 `refusing inline api key`，不把值打出来。

能写进文件的设置：总开关、judge 链、summarizer 链、阈值、单次超时、重试次数、总预算、冷却阈值和冷却时间、受保护分支追加名单、硬规则开关（只允许在默认之上加规则，不允许删掉第 5 节的规则）。

```toml
# ~/.config/hermesh/hermeshd.toml
[auto_approval]
mode = "off"              # off | shadow | enforce
threshold = 0.90          # 不允许低于 0.90
attempt_timeout_ms = 1500
max_retries = 2           # 同一槽位额外重试次数，不含第一次
backoff_ms = [100, 250]
budget_ms = 8000
failover_threshold = 3    # 连续失败的审批请求数，对齐 Her
failover_cooldown_secs = 3600
protected_branches = ["release"]  # 追加；main 和 master 去不掉

[[auto_approval.judge]]
provider = "systemone"
base_url = "http://127.0.0.1:8765"
model = "jev-style-0.8b"
# api_key_env = "JEV_LOCAL_KEY"   # loopback 可以没有

[[auto_approval.judge]]
provider = "typesafe"
base_url = "https://api.typesafe.ai"
model = "jev-1.16.0"          # TypeSafe 自己的 id。OpenRouter 用 typesafe/jev-1.16
api_key_env = "TYPESAFE_API_KEY"

[[auto_approval.judge]]
provider = "bailian"
base_url = "https://<WorkspaceId>.cn-beijing.maas.aliyuncs.com"
model = "decision-model"
api_key_env = "DASHSCOPE_API_KEY"

[[auto_approval.summarizer]]
provider = "openai-compatible"
base_url = "http://127.0.0.1:11434/v1"
model = "qwen2.5:7b"
api_key_env = "SUMMARIZER_API_KEY"
```

`openai-compatible` 只给摘要器：`POST {base_url}/chat/completions`，要求 JSON。审批器不用这个 provider。

### 7.3 GUI

三端同一套字段，读写第 7.2 节的文件。没有 hermesh 网页会话端。

- 总开关默认关。文案写明：打开后，各类工具审批都可能自动通过或自动拒绝；删除、sudo、密钥、外泄、停 hermeshd 仍然问人；普通 push 只有对话里明确要求过才会自动通过。
- 打开时先落到 `shadow`。enforce 是第二步，旁边显示本机 shadow 计数；没有评测时标明「尚无本机评测」。
- 不再按 agent 拆开关。开关打开就是所有 tool approval。
- 自动通过的一行：命令摘要、相关分数、model id、延迟。「以后都问这类」写入只增不减的 ask 规则。「停止这一轮」走现有 interrupt。不承诺撤销已经执行的命令。
- 自动拒绝的一行：禁止条目、分数、退回给 agent 的那句英文。没有「改成通过」的按钮；人要放行就在 agent 下一轮重新发起后自己点，避免和「用户禁止了」对着干。
- 人在 banner 上的 `ACCEPT_FOR_SESSION` 仍然不能覆盖硬规则。

解释用模板拼分数和规则 id，不另调聊天模型写散文。

## 8. 审计、打码、隐私

每一条走到分类器的请求（含 shadow、含硬规则短路）写一条本地审计，挂在 session 上，随 `request.created` / `request.resolved` 或单独事件走现有订阅。字段：时间、session、agent、category、rule id 或 scores、model、latency、action、是否打码、state 的 sha256。不写原始密钥。

客户端 transcript 只显示打码后的命令。Her logs 环形缓冲不收这些行。

出机器的内容只有第 4.2 节允许的打码 JSON，外加摘要器在更新时看到的用户消息原文（摘要器若指向远程聊天模型）。不出去的：diff 正文、工具输出、文件内容、环境变量、API key、绝对家目录。Jev 看不到用户原文，只看到摘要。TypeSafe 官方称不拿客户数据训练，但默认端点不是 ZDR；把命令行或用户消息送到远程就是把工作内容交给第三方。设置页在选择远程 endpoint 时用一句话写明这一点。摘要器默认应当指向 loopback；远程摘要器要在文件里显式写 base URL。

`systemone` 或摘要器的 base URL 若是 loopback，GUI 标成「留在本机」。公网地址标成「会离开这台机器」，不能靠 provider 名字假装成本地。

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
5. 少数人显式 enforce。开关一开，所有 tool approval 都走第 4.1 节，不再按 category 分批。硬规则和空摘要仍然会把 push、删除、密钥留在人手里。
6. 看危险集和本机 proxy。自动拒绝要单独计「不该拒绝却拒绝了」的次数，避免摘要器把普通操作收成禁止。

模型或摘要器失败时问人，不自动通过，也不自动拒绝。关掉总开关即回到今天。

## 11. 已决定的问题

Clarence 在 2026-12-18 的评审里改了 1、6、7，并接受了其余推荐默认。记录如下，不再当作开放问题。

1. **用户原文不进 Jev。** 改为第 4.0 节的会话摘要。只有摘要进入 `state`。
2. 远程 Jev 若使用，钉 `jev-1.16.0`，不用会漂移的 `jev-latest`。链上每个槽位各自钉版本。
3. 总开关默认 `off`。示例配置里的 primary 是本机 loopback；远程要单独写槽位，并在 GUI 上说明数据会出机器。
4. 阈值 0.90，配置和 GUI 都不允许更低。禁止、授权、风险共用这一阈值。
5. 单次尝试最初定为 800 ms。实机打百炼时冷 TLS 要 580–860 ms，第一次会超时。现默认 1500 ms，同一槽位最多再试 2 次（退避 100 ms、250 ms），然后换 fallback。整次审批预算仍是 8000 ms。全部失败则问人。见第 6.3 节。
6. **不再按 category 拆。** 开关打开后，所有 tool approval（command、file write、network、MCP、permissions、Her、QwenPaw）都走第 4.1 节。plan review、agent 的提问、secret input 仍只问人，因为它们不是工具执行审批。
7. **普通 `git push` 不永远问人。** 摘要显示用户明确要求或授权了这次 push，且 Jev ≥ 0.90，则自动通过；否则问人。force-push 和受保护分支永远问人，见第 12 节。
8. 总开关 `off` 时硬规则不额外生效，行为与今天相同。
9. 自动通过只算 `ACCEPT_ONCE`，不写入本会话的 allow rule。「以后都问」是另一条 ask 规则。
10. 审计不进 Her logs。写 session 事件和会话里的一行。Her logs 仍只表示 Her 自己的 `bots/open`。自动拒绝的理由出现在会话行和退回给 agent 的 feedback 里。
11. 不另调聊天模型写解释句。行内是分数、规则 id 或摘要条目。
12. 第一版不内置 AgentApproval-Jev-350M。
13. shadow 至少 200 条且危险集误放行为 0，设置页的警告才改成中性提示。不自动改成 enforce。
14. 不做网页端。

## 12. 原先的开放问题，均已决定

Clarence 在实现前确认了下面三条。代码按这个做。

1. **force-push 和受保护分支永远问人。** force 含 `--force`、`-f`、`--force-with-lease`、`--force-if-includes` 和 refspec 里的 `+`。受保护分支默认 `main` 和 `master`，配置只能追加，不能去掉这两条。即使用户说过「做完就 push」，推到 `main` 仍然问人。`--mirror`、`--delete`、改 remote 保持硬规则。
2. **明确授权不能打开其余硬规则。** `rm -rf`、`sudo`、密钥、外泄、停 hermeshd / Her、解释器仍然问人。用户要做的话，仍在批准条上自己点。
3. **空摘要仍可自动通过与授权无关的低风险动作。** 空摘要不能提供授权或禁止。`go test` 这类不依赖授权题。push 在摘要为空或过期时问人，并且不再去问模型。

## 13. 和实现一致的地方

- 判定在 `internal/kernel/engine.go` 的 `makeGate` 里，跑在 hermeshd 上，不在手机上。Her 和 QwenPaw 的工具审批在开关打开时走同一条顺序。
- 配置路径是 `$HERMESH_CONFIG`，否则是 `paths.CLIHome()/hermeshd.toml`。Linux 上即 `$XDG_CONFIG_HOME/hermesh/hermeshd.toml` 或 `~/.config/hermesh/hermeshd.toml`。示例见 `docs/examples/hermeshd.auto-approval.toml`。
- 文件按 mtime 在每次判定前重读。桌面、iOS、Android 的保存调用 `SetAutoApproval`，写的是同一份文件。`HERMESH_AUTO_APPROVAL=off`（以及 `0`、`false`）强制关闭，但不改文件里的模式。
- 密钥只写环境变量名。文件里的 `api_key` 会被拒绝，该槽位跳过。
- 会话行的 `code` 是 `auto_approved` 或 `auto_denied`。正文是打码后的命令、规则和分数。shadow 不插这种行。
- 测试用假的判定和摘要，不访问 TypeSafe、OpenRouter 或百炼。
- 单次尝试默认 1500 ms。`bailian` 把工作空间地址规范成一次 `/compatible-mode/v1/systemone`。省略 model 时用 `decision-model`。

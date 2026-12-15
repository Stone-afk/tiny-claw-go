# Feature Specification: 第 04 步用两种协议接入 DeepSeek / DeepSeek via two protocols

**规格 / Spec** [spec.md](./spec.md) · **技术方案 / Plan** [plan.md](./plan.md) · **任务 / Tasks** [tasks.md](./tasks.md) · **功能标识 / Feature Branch** `003-deepseek-providers`  
**基线版本 / Baseline Version** PLAN-v1.1 · **日期 / Date / Created** 2026-12-15  
**状态 / Status** 待审核 / Awaiting Review  
**输入 / Input** 第 04 讲与用户确认的服务商变更 / Lesson 04 and the requested service change

## 变更记录 / Change Log

2026-12-15 · v1.1 按用户要求将密钥移入本地 YAML，协议、模型与地址仍通过环境变量选择。 / Move the key to local YAML. Protocol, model and URL remain environment settings.

2026-12-15 · 用 DeepSeek 替换原课的智谱。两种协议共用一个 DeepSeek API Key，无需智谱、OpenAI 或 Anthropic 账号。第 03 步离线入口保持兼容。  
DeepSeek replaces the course vendor. Both protocols use one DeepSeek key. No other vendor account is required. Preserve the Step 03 offline entry point.

## 概述 / Overview

目标是让同一个 Agent 通过两种消息格式调用同一个 DeepSeek 模型。协议适配器负责翻译请求和响应，引擎保留执行工具的唯一权限。  
One agent calls the same DeepSeek model through two message formats. Adapters translate messages. The engine alone dispatches tools.

## User Scenarios & Testing / 用户场景与测试

### User Story 1 - OpenAI Chat Completions (Priority: P1)

作为调用者，我希望用 OpenAI 格式访问 DeepSeek，从而复用现有工具循环。 / As a caller, I want DeepSeek Chat Completions to work with the existing tool loop.

**Why this priority / 原因** 首条真实接入路径。 / First live service path.  
**Independent Test / 独立测试** 本地捕获请求并返回多调用样本。 / Capture requests locally and return multiple calls.  
**Acceptance Scenarios / 验收** AC-001、AC-002、AC-005

### User Story 2 - Anthropic Messages (Priority: P2)

作为调用者，我希望切换消息协议并继续使用相同模型和密钥。 / As a caller, I want to switch protocols while retaining the model and key.

**Why this priority / 原因** 验证引擎与协议解耦。 / Verify engine independence.  
**Independent Test / 独立测试** 本地检查混合内容块及工具结果分组。 / Verify mixed blocks and grouped results locally.  
**Acceptance Scenarios / 验收** AC-003、AC-004、AC-005

### User Story 3 - 运行演示 / Run the demo (Priority: P3)

作为学习者，我希望显式选择联网模式，未配置账号时仍能离线练习。 / As a learner, I want opt-in network access and a credential-free offline demo.

**Why this priority / 原因** 组合两种适配器与现有引擎。 / Integrate both adapters with the engine.  
**Independent Test / 独立测试** 使用本地端点、假密钥和固定天气观察运行 CLI。 / Exercise the CLI with local endpoints, dummy credentials and fixed weather.  
**Acceptance Scenarios / 验收** AC-006–008

### Edge Cases / 边界

空工具列表、多个调用、空候选、无效响应、请求失败、缺密钥及未知协议均需独立可辨。 / Distinguish absent tools, multiple calls, empty choices, invalid responses, request errors, missing keys and unknown protocols.

## Requirements / 需求

### Functional Requirements / 功能需求

| ID | 行为 / Behavior | 验收 / Acceptance |
|---|---|---|
| FR-001 | `NewOpenAIProvider(apiKey, baseURL, model string)` 实现现有 LLMProvider。保留 system、user、assistant 正文与函数调用。带 ToolCallID 的观察转为 tool 消息。 / Preserve roles, content and function calls. Map identified observations to tool messages. | AC-001–002 |
| FR-002 | `NewAnthropicProvider(apiKey, baseURL, model string)` 实现相同接口。系统指令放顶层 system，正文与调用映射为 text 和 tool_use，同批结果合为一条 user 消息。 / Use top-level system, typed content blocks and one user turn per batch of results. | AC-003–004 |
| FR-003 | 两条 DeepSeek 路径均显式发送 `thinking.type=disabled`。只读取公开文本与工具调用。 / Explicitly disable model thinking on both DeepSeek paths and consume only public text and calls. | AC-005 |
| FR-004 | 按下表选择协议、地址、凭证和模型。没有显式协议时禁止联网。 / Resolve configuration below. Never contact a service without explicit protocol selection. | AC-006 |
| FR-005 | 联网模式使用 `NewAgentEngine(p, r, workDir, false)`，默认询问北京天气是否适合跑步，保留命令行自定义提示词。`get_weather` 要求非空字符串 city，按原 ID 返回标有“模拟”的晴天、25°C 结果。 / Disable extra planning online, accept custom prompts, and default to a Beijing running question. Require a nonempty city and label the correlated weather result as simulated. | AC-007–008 |

### 配置契约 / Configuration contract

| LLM_PROTOCOL | 服务 / Service | 默认 LLM_BASE_URL / Default | 默认 LLM_MODEL / Default |
|---|---|---|---|
| 未设置或空 / Unset or empty | 本地 echo，保留第 03 步规划 / Offline echo with planning | 不使用 / Unused | 不使用 / Unused |
| openai | DeepSeek Chat Completions | `https://api.deepseek.com` | `deepseek-flash` |
| anthropic | DeepSeek Messages | `https://api.deepseek.com/anthropic` | `deepseek-flash` |

两种联网模式只从当前工作目录的 `config.local.yaml` 顶层字段 `LLM_API_KEY` 读取 DeepSeek 密钥。文件缺失、YAML 解析失败或密钥为空时，在请求前退出。离线模式不读取该文件。可用非空 `LLM_BASE_URL` 和 `LLM_MODEL` 覆盖默认值。密钥会发送到所选地址，仅使用可信端点。  
Online modes read only the top-level LLM_API_KEY from config.local.yaml in the working directory. Fail before sending on a missing file, malformed YAML or blank key. Offline mode skips the file. Nonempty URL and model overrides take precedence. Only use trusted destinations since they receive the key.

### Key Entities / 核心对象

`Generate(ctx, history, availableTools)` 继续接收统一消息和工具声明。响应为 assistant 消息，保留正文、调用顺序、ID、名称及 JSON 参数。工具名、描述、输入结构及必填项须完整传递。  
Preserve the existing Generate contract. Keep assistant text, ordered calls, IDs, names, JSON arguments and full tool declarations including required inputs.

### Non-Functional Requirements / 非功能需求

保留 Run、Registry、schema 与取消语义。密钥不得写入源码、日志或错误输出。自动化测试不访问外部服务。模型思考模式与引擎额外的规划请求独立控制，本步无需在历史中保存模型推理字段。  
Preserve interfaces and cancellation. Keep credentials out of source, logs and errors. Automated tests use no external service. Model thinking and engine planning are independent. No reasoning fields enter history.

## Success Criteria / 成功标准

### Measurable Outcomes / 可测结果

| ID | 输入与动作 / Given and when | 预期 / Then |
|---|---|---|
| AC-001 | OpenAI 格式分别带工具与不带工具 / With and without definitions | POST `/chat/completions`，模型、角色与工具结构正确，无工具时省略 tools。 / Correct model, roles and definitions. Omit tools when absent. |
| AC-002 | 正文加两个函数调用，再回传结果 / Text plus two calls followed by observations | 两个 tool 结果逐一匹配原 ID。空 choices、非法参数 JSON 或请求失败须报错。 / Match both IDs. Reject empty choices, malformed arguments and request failures. |
| AC-003 | Anthropic 格式使用默认路径前缀 / Default Anthropic prefix | POST `/anthropic/v1/messages`，保留顶层 system、模型及输入结构。空工具时省略 tools。 / Preserve system, model and input schema. Omit absent tools. |
| AC-004 | 多个 text 与两个 tool_use 交错 / Mixed text and two calls | 顺序拼接公开文本。紧随的 user 消息含两个 ID 匹配的 tool_result。请求失败或无有效内容时返回错误。 / Join public text in order, group both matching results in the next user turn and surface request or empty-response errors. |
| AC-005 | 两种协议捕获首轮与工具回传轮 / Inspect both turns for each protocol | 每次均禁用模型思考，回传后能读取最终回答。 / Model thinking stays disabled and the final answer is readable. |
| AC-006 | 仅密钥、默认配置、覆盖配置、缺密钥、未知协议 / Key alone, defaults, overrides and invalid settings | 仅密钥仍离线。两种协议按表取值，覆盖时保留路径前缀。错误配置在发请求前非零退出，stderr 指明配置项且不泄露密钥。 / Key alone stays offline. Honor defaults and overrides including path prefixes. Reject invalid configuration before sending, with nonzero exit and redacted diagnostics. |
| AC-007 | 两种协议分别用本地端点模拟北京天气问答 / Local scripted weather session for each protocol | 两次 Action、一次 get_weather、零次 Thinking。第二轮收到同 ID 模拟结果，stdout 输出最终回答，退出 0。缺 city 不返回成功天气。 / Two actions, one tool, no planning. Return the matching observation, print the answer and exit zero. Missing city cannot succeed. |
| AC-008 | 根目录运行全量测试及默认 CLI / Run all tests and default CLI | `go test ./...` 与 `go run ./cmd/claw` 均退出 0，原离线两轮一次 echo。真实调用结果单列，未执行时标明未验证。 / Both exit zero. Retain two offline rounds with one echo. Report live status separately. |

### 运行示例 / Concrete cases

在项目根目录创建仅自己可读写的 `config.local.yaml`，示例如下。 / Create a private config.local.yaml at the project root.

```yaml
LLM_API_KEY: "your-deepseek-api-key"
```

从项目根目录运行以下命令，每条均会访问 DeepSeek，可能产生费用。 / Run from the project root. Each command contacts DeepSeek and may incur charges.

```sh
LLM_PROTOCOL=openai go run ./cmd/claw
LLM_PROTOCOL=anthropic go run ./cmd/claw
```

AC-007 模拟结果示例 / Example simulated observation: `北京（模拟）：晴，25°C`。真实模型措辞不做固定断言。 / Live wording can vary.

## Assumptions / 假设与依据

2026-12-15 · [DeepSeek 接入与模型 / Endpoints and models](https://api-docs.deepseek.com/zh-cn/) · [Messages](https://api-docs.deepseek.com/zh-cn/guides/anthropic_api/) · [思考模式 / Thinking](https://api-docs.deepseek.com/zh-cn/guides/thinking_mode/) · [工具调用 / Tool calls](https://api-docs.deepseek.com/zh-cn/guides/tool_calls/)

## 治理与非目标 / Governance and exclusions

沿用前一步的功能准则，行为变更先写失败测试。若默认模式联网或泄露密钥，停止交付并撤回第 04 步增量。范围不含真实天气、流式输出、第三方厂商认证或第 03 步改写。  
Use tests first. Block delivery and revert Step 04 on unintended network access or credential exposure. Exclude live weather, streaming, other vendors' authentication and Step 03 rewrites.

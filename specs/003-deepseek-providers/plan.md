# Implementation Plan / 第 04 步 DeepSeek 双协议接入

**规格 / Spec** [spec.md](./spec.md) · **技术方案 / Plan** [plan.md](./plan.md) · **任务 / Tasks** [tasks.md](./tasks.md)  
**基线版本 / Baseline Version** PLAN-v1.1 · **日期 / Date / Created** 2026-12-15  
**状态 / Status** 待审核 / Awaiting Review  

## Summary / 目的与输入

2026-12-15 初版。按用户的 DeepSeek 选择及已批准的 FR-001–005 为同一个引擎增加两个可替换的协议适配器。原课仅提供 SDK 版本和天气演示参考。  
Initial design. Both protocols serve the existing engine with DeepSeek. The approved spec governs behavior. The course supplies SDK versions and the demo scenario.

### 现状与调研 / Snapshot and research

| 依据 / Source | 观察与决策 / Finding and decision |
|---|---|
| fc69cc6 加未提交第 03 步 / plus uncommitted Step 03 | 已核对 cmd/claw/main.go、internal/engine/loop.go、internal/provider/interface.go。现有 CLI 仅 echo，引擎按 ID 回传观察。保护当前快照，不从 HEAD 重建。 / Preserve the current offline CLI and ID-based engine snapshot including local changes. |
| [原课依赖 / Course versions](https://github.com/bigwhite/publication/blob/d7b629e986a709643454c042598518dd8cac25e9/column/timegeek/build-agent-harness-from-scratch/ch04/go-tiny-claw/go.mod) | 复用两个确切版本。 / Pin both versions below. |
| 本地 SDK / Local SDKs · client.go, option/requestoption.go, chatcompletion.go, message.go | 源码确认顶层客户端读取其他厂商环境。使用只保存显式选项的服务构造器，路径分别为 chat/completions、v1/messages。 / Services take explicit options and avoid ambient client credentials. |
| [DeepSeek](https://api-docs.deepseek.com/zh-cn/) · [Messages](https://api-docs.deepseek.com/zh-cn/guides/anthropic_api/) · [Thinking](https://api-docs.deepseek.com/zh-cn/guides/thinking_mode/) | 2026-12-15 核对两基址、模型、批量结果和禁用思考参数。真实账号可用性尚未验证。 / Official protocol contracts checked. Account availability remains unverified. |

以上来源为直接证据。推断现有消息结构足够，由本地双调用往返验证，无独立原型。  
Direct evidence above. Validate the inferred schema fit through local two-call exchanges.

## Technical Context / 技术环境

Go 1.25.0，实测工具链 go1.25.14 darwin/amd64。模块 github.com/stone/tiny-claw-go。直接依赖 github.com/openai/openai-go/v3 v3.30.0、github.com/anthropics/anthropic-sdk-go v1.30.0、go.yaml.in/yaml/v3 v3.0.5。仅允许必要间接依赖及校验和。  
Use the pinned Go modules with only required transitive dependencies and checksums.

## Constitution Check / 原则

项目准则为模板。设计前后沿用测试先行、工具执行权归引擎、默认离线和凭证隔离。禁止修改引擎及共享接口、增加第三种协议、流式生成、真实天气或额外配置框架。  
The constitution is a template. Preserve tests first, engine authority, offline defaults and credential isolation. Exclude shared contract changes, streaming, live weather and additional configuration frameworks.

## Project Structure / 文件与职责

### Documentation / 文档

本目录三份文档共同约束实现。 / The three linked files define the contract.

### Source Code / 代码

- internal/provider/{openai,anthropic}.go 及各自的 _test.go 只转换协议并发请求，禁止执行工具。 / Translate requests and replies only. Never dispatch tools.
- cmd/claw/main.go 和 main_test.go 负责模式、依赖注入、演示和退出。 / Own mode selection, injection, demo and exit handling.
- go.mod、go.sum 记录版本。internal/engine、schema、tools 与既有接口测试只读。 / Pin modules. Engine, schema, registry and interface tests are read-only.

### 接口与数据流 / Contracts and flow

```go
NewOpenAIProvider(apiKey, baseURL, model string) *OpenAIProvider
NewAnthropicProvider(apiKey, baseURL, model string) *AnthropicProvider
Generate(ctx context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error)
```

CLI → NewAgentEngine(p, r, workDir, enableThinking) → Generate → SDK → assistant → Registry.Execute → 带 ToolCallID 的 user 观察 → Generate。  
The engine owns history and dispatch. Adapters preserve caller context, copy ordered messages and return a fresh assistant response.

| 共享数据 / Data | OpenAI | Anthropic |
|---|---|---|
| system | system 消息 / message | 顶层 / top-level system |
| 普通用户 / user | user | user text |
| assistant | content + tool_calls，参数 JSON 字符串 / JSON argument string | text + tool_use，input 对象 / object |
| ToolCallID | 每个结果一条 tool 消息 / one per result | 同批连续结果按 ID 合成一条 user 消息 / group tool_result blocks in one user turn |
| ToolDefinition | function.parameters | input_schema |

两条路径保留完整输入结构及 required，零工具省略 tools。每次请求输出 thinking.type=disabled。参数 JSON 非法、缺失调用标识、无有效响应或请求失败时返回可辨认错误，不回显原始响应或密钥。保留上下文取消原因。  
Preserve schemas, omit empty tools and explicitly disable model thinking. Reject malformed arguments, missing call identities and unusable replies. Keep cancellation detectable and redact upstream diagnostics.

### PLAN-001 · US1 OpenAI

T001 → T002。现有 Provider 仅有接口。以 openai.NewChatCompletionService 显式设置基址与 Bearer 密钥，POST /chat/completions。读取首个 choice 的正文和全部函数调用，校验参数并保序。空 choices 报错。  
Use explicit service options. Validate and preserve every function call in the first choice. Reject empty choices. Scope and evidence are T001–002, AC-001, AC-002, AC-005.

### PLAN-002 · US2 Anthropic

T003 → T004。共享模块清单，待 P1 合入后开始。anthropic.NewMessageService 显式设置 x-api-key、地址及 Messages 所需版本头，max_tokens=4096。保留 /anthropic 前缀。仅拼接公开 text，逐个解析 tool_use，按上表回传。  
After P1, preserve the URL prefix and required Messages headers. Join public text in order and retain each tool call. Scope and evidence are T003–004, AC-003, AC-004, AC-005.

### PLAN-003 · US3 CLI

T005 → T006 → T007。依赖两个适配器。先读 LLM_PROTOCOL，空值直接沿用 Mock 和规划。显式 openai 或 anthropic 才从工作目录 config.local.yaml 读取 LLM_API_KEY，并读取环境变量 LLM_BASE_URL、LLM_MODEL。按规格表选择默认值并保留覆盖路径。协议未知或缺密钥时在请求前退出。  
Resolve protocol first. Preserve offline planning when unset. Apply the specified DeepSeek defaults and explicit overrides only for valid online modes. Fail before network access on configuration errors.

联网模式关闭引擎规划，默认询问北京天气是否适合跑步，参数可覆盖。仅注册 get_weather，校验工具名与非空 city，关联原 ID，成功返回模拟晴天 25°C，失败返回 IsError。stdout 保留回答，stderr 记录阶段和脱敏诊断。  
Use the online weather registry with planning off. Accept prompt overrides, validate name and city, correlate simulated results or errors and separate answer from diagnostics. Scope and evidence are T005–007, AC-006–008.

## Complexity Tracking / 选择与风险

| 方案 / Option | 取舍 / Decision |
|---|---|
| 两个 SDK 服务 / Two SDK services | 复用协议类型，增加依赖但避免手写整个 HTTP 协议。独立转换便于扩展，不引入公共框架。 / Typed services reduce manual wire handling with two dependencies. No shared framework. |
| 显式参数 / Explicit options | 顶层客户端更短但可能附带无关凭证。保持地址前缀，使用本地假环境验证。 / Avoid ambient vendor defaults. Verify headers and prefixes locally. |
| 非思考模式 / Thinking off | 避免额外历史字段与规划请求。只承诺本次 DeepSeek 路径。 / Avoid extra history fields and planning requests. Only DeepSeek is in scope. |

泄密、隐式联网、ID 错配或破坏离线兼容立即停止交付。按各段基线逆序撤回 P3、P2、P1，模块文件随对应段恢复。不得覆盖第 03 步和用户文件。  
Stop on leaks, unsolicited traffic, mismatched IDs or offline regressions. Revert isolated deltas in reverse order with their module files.

## Verification / 验证策略与验收

新增构造器首次编译缺失只作记录。先用最小可编译签名和明确错误返回取得行为失败，再实现协议，保留原断言。CLI 直接对旧入口取失败。  
Missing symbols alone do not count as RED. Use a temporary error-only method before implementing each new API. Exercise the existing CLI directly.

| per_plan_checks | 独立风险 / Risk | 追踪 / Trace |
|---|---|---|
| `go test ./internal/provider -run OpenAI` | 字符串参数与 tool 结果 / Argument strings and result IDs | FR-001, FR-003 → AC-001, AC-002, AC-005 → PLAN-001 T001–002 |
| `go test ./internal/provider -run Anthropic` | 消息分组与混合块 / Batching and mixed blocks | FR-002, FR-003 → AC-003, AC-004, AC-005 → PLAN-002 T003–004 |
| `go test ./cmd/claw` | 配置、脱敏、注入及两轮闭环 / Configuration, redaction and CLI wiring | FR-004, FR-005 → AC-006, AC-007, AC-008 → PLAN-003 T005–006 |

**final_acceptance_checks** · T007，AC-007、AC-008。三个增量获准合入并完成隔离收敛后，由 Controller 在根目录执行一次。 / After approved integration and convergence, run once from the module root.

1. `go test ./...`、`go run ./cmd/claw` 均需退出 0。默认两轮一次 echo。复用本地协议用例的 2 Action、1 工具、0 Thinking 证据。 / Require successful regression and offline exits. Reuse local protocol counts.
2. 真实联测单列。仅在用户授权联网费用后，在模块根目录运行 CLI，由它从 config.local.yaml 读取 LLM_API_KEY，清除地址覆盖，分别用两种协议请求官方端点。禁止回显或复制密钥。未运行须注明，模型自然措辞不作固定断言。 / Separately report live results. Only with authorization for billable traffic, let the CLI read config.local.yaml at the module root, clear URL overrides and use official endpoints. Never log credentials or require exact live wording.

L1 追踪、L2 编译与 gofmt、L3 转换与配置、L4 本地 HTTP 和 CLI、L5 凭证隔离与取消。无生产部署或负载验证。保存任务、命令、环境、退出码、脱敏结果、快照摘要。相关输入改变只复验受影响项。  
Verify traceability, build, formatting, mapping, local HTTP, CLI, credential isolation and cancellation. No load or deployment checks. Bind redacted evidence to tasks and snapshots.

## Task Contract / 授权与预算

Codex · Spec Kit 1.5.0 · Planner gpt-6.2-astra high · Coder gpt-6-astra low (ponytail full) · Auditor gpt-6.2-astra medium。固定角色，实际模型不可见记 unknown。  
Pinned roles. Planner and fresh auditor are read-only. No supplemental audit writes.

仅允许任务所列文件和相应勾选。分段前保存独立基线及任务摘要。禁止改写验收、复制 config.local.yaml、擅自提交或扩大接口。新增范围回到审批。  
Allow only named paths and task ticks. Capture baselines and task hashes. No weakened checks, secret copies, commits or scope changes without approval.

| 范围 / Scope | 风险 / Risk | 文件 / Files | 生产、测试行 / Production, tests | 规划、编码、验证点 / Design, code, verify |
|---|---|---:|---|---|
| PLAN-001 | 中 / Medium | 4 | 80–130, 100–180 | 12.8 / 1.6 / 17.6 |
| PLAN-002 | 中 / Medium | 4 | 95–150, 100–180 | 13.6 / 1.7 / 18.7 |
| PLAN-003 | 中 / Medium | 2 | 55–100, 90–160 | 13.6 / 1.7 / 18.7 |
| 合计 / Total | 中 / Medium | 8 | 230–380, 290–520 | 40 / 5 / 55 |

每点约一分钟，逐项记录偏差。模块校验和单列。每段独立审查，集成仅核对结构。 / Estimate one minute per point and track deviations. Count checksums separately. Review each increment before structural integration.

**决策 / Decision** 保留引擎边界，显式切换协议，默认离线，以本地往返为可重复证据。 / Keep the engine stable, protocols explicit and offline exchanges reproducible.

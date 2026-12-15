# Implementation Plan / 第 03 步可选规划

**规格 / Spec** [spec.md](./spec.md) · **技术方案 / Plan** [plan.md](./plan.md) · **任务 / Tasks** [tasks.md](./tasks.md)  
**基线版本 / Baseline Version** PLAN-v1  
**日期 / Date / Created** 2026-12-15  
**状态 / Status** 待审核 / Awaiting Review  

## Summary / 目的与依据

2026-12-15 初版，覆盖 US1、US2。两个交付增量共用同一审批基线，按任务清单顺序执行。  
Initial design for US1 and US2. Both increments share one review baseline and execute in task order.

### Research / 调研与当前快照

| 来源 / Source | 结论与可信度 / Finding and confidence |
|---|---|
| 第 03 步原始要求、获批规格 / Request and approved spec | FR-001–005、AC-001–008 是验收依据。 / Binding scope. |
| fc69cc6 · internal/engine/loop.go, engine_test.go | 每轮一次 Generate。已有取消检查、调用上限与观察回传。 / Observed single request, cancellation, cap and feedback. |
| fc69cc6 · cmd/claw/main.go, main_test.go | 已有 echo，Mock 忽略工具定义，旧测试用 nil 请求行动。 / Observed echo, ignored definitions and nil in action tests. |
| fc69cc6 · internal/provider/interface.go, internal/tools/registry.go | 接口支持逐次传工具及返回结果。 / Observed contracts already support per-request tools and results. |

以上仓库事实均直接核对源码。推断可用现有测试替身验证，无新外部依赖或需单独验证的厂商假设。  
Direct source observations support using existing doubles. No vendor assumptions, dependency research or separate prototype required.

## Technical Context / 技术背景

Go 1.25.0 · github.com/stone/tiny-claw-go · 标准库、本地 CLI、单次 Run 内存历史。每轮最多增加一次请求，收尾轮同样适用。  
Standard library, local CLI and per-run history. Planning adds one request per enabled round including the last.

## Constitution Check / 原则检查

项目准则仍为模板。按获批功能准则，设计前后均保留模块、工具授权边界及测试先行。无 SDK、Bash、持久化、新参数开关或新依赖。  
Under the approved feature rules, retain module identity, execution boundaries and tests first. No SDK, Bash, storage, new CLI option or dependency.

## Project Structure / 结构与职责

### Documentation / 文档

本目录三件套包含调研、契约、验收和任务。 / The three linked documents contain decisions, contracts, acceptance and tasks.

### Source Code / 代码

- internal/engine/loop.go 持有配置和局部历史，负责阶段、错误、分派及输出，不依赖 Mock 判据。 / Engine owns configuration, history, errors, dispatch and output independently of mock heuristics.
- cmd/claw/main.go 注入离线组件与开关，负责参数和退出，不自行执行计划。 / CLI injects components and handles arguments and exit without executing plans.
- 两个对应测试文件保护原有断言。Provider、Registry、schema 只读。 / Preserve existing assertions. Interfaces and schema stay read-only.

### Contracts / 第 04 步接口与数据流

```go
NewAgentEngine(p provider.LLMProvider, r tools.Registry, workDir string, enableThinking bool) *AgentEngine
Run(ctx context.Context, userPrompt string) error
Generate(ctx context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error)
GetAvailableTools() []schema.ToolDefinition
Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult
```

| 阶段 / Stage | 输入、输出及不变量 / Inputs, outputs and invariants |
|---|---|
| Thinking (Plan) | EnableThinking 为真才传 nil。非空正文新建 RoleAssistant、Content 消息，丢弃其余字段。 / When enabled, pass nil and copy only nonempty text into a fresh assistant entry. |
| Action | 读取本轮目录，追加完整回复。无调用时回答并结束。 / Fetch current definitions, retain the full reply and stop on no calls. |
| Observation | 按序执行 Action 调用，沿用带对应 ToolCallID 的 user 结果，再进入下一轮。 / Execute in order and append correlated user observations before the next round. |

每次生成前后检查取消，拒绝 nil 或非 assistant 回复。阶段日志每次请求一条，公开计划另记 stderr。生成错误以阶段名和 %w 包装。  
Check cancellation around generation. Reject nil or non-assistant replies. Log one stage marker per request and separate public text on stderr. Wrap generation errors with stage and cause.

### PLAN-001 · US1 引擎 / Engine

T001 → T002 → T003。以 fc69cc6 的引擎为基线，先证实缺失行为，再修改 loop.go、engine_test.go 及 CLI 构造点。旧调用传 false，表驱动用例按行传值。交付上表循环，保留八次上限。  
Start from the original engine. Capture behavior failures before migrating all callers together. Keep existing callers disabled and configure each new case. Preserve eight-call limit.

### PLAN-002 · US2 演示 / Demo

依赖 P1 审核后的快照。T004 → T005 → T006。仅改 main_test.go、main.go。CLI 传 true，每个 Mock 实例仅在有定义时递增行动计数。第一次请求 echo，第二次按调用 ID 查找观察并返回。保留 stdout 与退出码。  
Use the reviewed P1 snapshot. Enable the CLI flag. Count actions per mock instance only when definitions exist. Request echo then answer from the matching observation. Preserve stdout and exit behavior.

## Complexity Tracking / 权衡与风险

| 选择 / Choice | 收益与代价 / Trade-off |
|---|---|
| 显式 bool / Required flag | 需同步迁移，编译可发现遗漏。可变参数会留下含义不明的旧调用。 / Migration is explicit. Variadic arguments would hide old callers. |
| 复用 Generate / Reuse Generate | 仅开启时增加请求。新接口或消息类型增加适配维护成本，当前无扩展需求。 / Extra requests only when enabled. New methods or types would burden adapters without current benefit. |
| 纯文本计划 / Text-only projection | 防止计划调用污染历史。仅演示依赖非空目录区分阶段。 / Prevent call leakage. Only the demo relies on a populated catalog. |

发现计划执行、输出回归或范围扩大即停止。按独立差异逆序撤回 P2 再 P1，保留用户改动。  
Stop on plan execution, output regressions or scope expansion. Revert isolated P2 then P1 deltas, preserving unrelated edits.

## Verification / 验证与验收

| per_plan_checks | 风险与证据 / Risk and evidence | 追踪 / Trace |
|---|---|---|
| PLAN-001 | 阶段错序、越权、错误丢失 / Ordering, authorization and errors · go test ./internal/engine · go test ./cmd/claw -run '^$' | FR-001–003 → AC-001–005 → T001–003 |
| PLAN-002 | 计数、观察、输出兼容 / Counting, observation and output · go test ./cmd/claw | FR-004–005 → AC-006–007 → T004–005 |

**final_acceptance_checks** · T006，FR-005 → AC-007、AC-008。P1 和 P2 获准集成并在隔离副本收敛后，Controller 在模块根目录统一记录一次以下证据。  
After approved integration and isolated convergence, the controller records these offline checks once at module root.

1. `go test ./...` 全包退出 0。 / All packages exit successfully.
2. `go run ./cmd/claw` 对照规格 stdout，stderr 记录 Thinking、Action、echo 各 2、2、1 次，退出 0。 / Match specified stdout, count stages and execution, verify exit zero.

L1 需求追踪、L2 编译与格式、L3 单元、L4 本地 CLI。无真实服务、负载或生产操作，L5、L6 不适用。每次保留任务、命令、环境、退出码、输出及代码测试摘要。相关输入变化只复验受影响项。  
Use traceability, build/format, unit and offline CLI checks. No live or load testing. Bind evidence to tasks, commands, environment, exits, output and snapshot, invalidating only affected checks.

## Task Contract / 执行边界与预算

Codex · Spec Kit 1.5.0 · Planner gpt-6.2-astra high · Coder gpt-6-astra low (ponytail full) · Auditor gpt-6.2-astra medium。固定路由，实际模型不可见时记录 unknown。  
Pinned roles. Planner and fresh auditor read only. No supplemental audit writes. Record unknown when actual routing is hidden.

仅允许当前任务列出的路径及对应完成勾选。每段隔离保存起始快照、任务摘要和实际投入。不得削弱测试、扩大 API 或自行提交。变更范围需重新审批。  
Allow only listed changes and matching task ticks. Capture each baseline, task digest and actual effort. No weakened tests, additional APIs or unapproved commits. Scope changes require review.

| 范围 / Scope | 风险 / Risk | 文件 / Files | 生产、测试行 / Production, test lines | 规划、编码、验证点 / Design, code, verify |
|---|---|---:|---|---|
| PLAN-001 | 中 / Medium | 3 | 20–45, 60–120 | 24 / 3 / 33 |
| PLAN-002 | 低 / Low | 2 | 15–30, 30–60 | 16 / 2 / 22 |
| 合计 / Total | 中 / Medium | 4 | 35–75, 90–180 | 40 / 5 / 55 |

100 点按 100 分钟估算，偏差触发复核。每段独立验证和人工审核，集成仅做结构检查。  
Estimate one minute per point and review drift. Verify and review each increment independently. Integration uses structural checks only.

**决策 / Decision** 先隔离执行权，再启用演示。最终交接复用以上接口。 / Establish action authority first, enable the demo second and hand off the contracts above.

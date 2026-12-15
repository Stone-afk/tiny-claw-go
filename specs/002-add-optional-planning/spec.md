# Feature Specification: 第 03 步可选规划 / Optional planning

**规格 / Spec** [spec.md](./spec.md) · **技术方案 / Plan** [plan.md](./plan.md) · **任务 / Tasks** [tasks.md](./tasks.md)  
**基线版本 / Baseline Version** PLAN-v1  
**日期 / Date / Created** 2026-12-15  
**状态 / Status** 待审核 / Awaiting Review  
**功能标识 / Feature Branch** `002-add-optional-planning`（来源 / source `main@fc69cc6`）  
**输入 / Input** 第 03 步需求及获批拆分 / Step 03 request and approved breakdown

## 变更记录 / Change Log

2026-12-15 · 增加公开规划开关，构造调用新增必传布尔值。无认证变更。  
Add public planning with a required constructor flag. Authentication is unaffected.

## 概述 / Overview

调用者可以为每轮多花一次请求，让行动参考一条可见的下一步建议。计划没有执行权限。  
Callers can spend one extra request per round to inform the action with a visible next step. Plans cannot authorize execution.

## User Scenarios & Testing / 用户场景与测试

### User Story 1 - 每轮可选计划 / Optional planning per round (Priority: P1)

作为引擎调用者，我希望开启规划后本轮行动能看到计划，关闭时节省请求。  
As an engine caller, I want actions to see the current plan when enabled and to skip the extra request otherwise.

**优先原因 / Why this priority** 工具执行边界由引擎保证。 / The engine controls tool execution.  
**独立验证 / Independent Test** 对同一两轮脚本切换开关，检查请求、历史和执行次数。 / Compare requests, history and executions across both modes.  
**验收场景 / Acceptance Scenarios** AC-001–005

### User Story 2 - 离线演示 / Offline demonstration (Priority: P2)

作为命令行用户，我希望看到阶段和简短计划，同时让脚本继续读取原有输出。  
As a CLI user, I want to follow each stage while keeping existing output usable by scripts.

**优先原因 / Why this priority** 演示依赖引擎契约。 / The demo relies on the engine contract.  
**独立验证 / Independent Test** 分开捕获输出与日志，替换一次观察值检查回答。 / Capture streams separately and vary the observation.  
**验收场景 / Acceptance Scenarios** AC-006–008

### Edge Cases / 边界

空文本、计划夹带调用、阶段失败见 AC-002、003、005。空参数见 AC-007。  
See AC-002, 003 and 005 for empty plans, unsolicited calls and failures, and AC-007 for empty input.

## Requirements / 需求

### Functional Requirements / 功能需求

| ID | 契约 / Contract | 验收 / Acceptance |
|---|---|---|
| FR-001 | `NewAgentEngine(p, r, workDir, enableThinking)` 设置 `EnableThinking`。开启时每轮先 `Generate(ctx, history, nil)`，关闭时跳过。每轮行动使用 `Generate(ctx, history, availableTools)`。 / The flag adds a tool-free Plan before every Action, including the final round. Action receives current definitions. | AC-001 |
| FR-002 | 仅将非空计划正文作为一条普通 assistant 消息追加并显示在 stderr。丢弃计划的调用及关联 ID。 / Append and display only nonempty plan text. Discard calls and IDs. | AC-002, AC-003 |
| FR-003 | 保留完整 Action 响应。仅其结构化调用能执行工具，结果按调用 ID 回传。无调用则结束。模型失败须标明 Thinking 或 Action 并保留错误原因。 / Keep the full Action, execute only its calls, correlate results by ID and finish on no calls. Preserve cause and stage on failure. | AC-004, AC-005 |
| FR-004 | 离线演示开启规划。Mock 按工具列表空或非空区分计划与行动，仅行动推进计数。提供 echo 并按真实观察回答。 / Enable planning in the demo. Only requests with tool definitions advance the mock action count. Answer from the echo observation. | AC-006 |
| FR-005 | 阶段和公开计划写入 stderr，stdout 保持兼容。交付运行证据与下一步接口。 / Log stages and public plans to stderr, preserve stdout and report results and reusable contracts. | AC-007, AC-008 |

### Key Entities / 核心对象

Plan（Thinking）是简短公开建议，如“先回显输入”。Action 是行动或最终回答。Observation 是带调用 ID 的工具结果，不请求模型。  
Plan is a public next step. Action requests work or answers. Observation records the identified result without a model request.

### Non-Functional Requirements / 非功能需求

保留 Run、Provider、Registry、取消处理、每次运行独立历史和八次工具上限。演示离线且可重复，禁止输出内部推理。  
Preserve Run, Provider, Registry, cancellation, fresh histories and the eight-call cap. Keep the demo deterministic and offline. Never print private reasoning.

## Success Criteria / 成功标准

### Measurable Outcomes / 可测结果

以下均为预期，按同一脚本比较。 / Expected outcomes for the same script.

| ID | 输入与操作 / Given and when | 预期 / Then |
|---|---|---|
| AC-001 | 两轮脚本切换开关 / Toggle planning | 开 / On: Plan → Action → Plan → Action。关 / Off: Action → Action。均执行一次工具，第二轮可见结果。 / One execution in either mode, visible in round two. |
| AC-002 | 计划同时返回文本和调用 / Plan includes text and a call | 本轮 Action 只多一条纯文本 assistant 计划，计划调用执行零次。 / Action sees one extra text-only assistant entry. No plan call runs. |
| AC-003 | 计划正文为空串 / Empty plan string | 历史不增加，仍进入 Action。 / History unchanged. Action still runs. |
| AC-004 | 首次 Action 返回文本及调用，第二次无调用 / First action includes text and a call, second has no calls | 历史包含完整行动与匹配的结果，第二次回答后结束。 / Retain the full action and matching result. Stop after the second answer. |
| AC-005 | 首轮分别让两阶段返回错误 / Fail each stage separately in round one | 阶段可辨，errors.Is 匹配原错，无工具执行。规划失败时不调用 Action。 / Identify stage and original cause. No execution. Plan failure prevents Action. |
| AC-006 | 两次行动前各插入计划，将观察改为 changed / Interleave plans and substitute changed as the observation | 首次行动请求 echo，第二次回答 changed，行动计数为 2。 / Request echo then answer changed. Count two actions. |
| AC-007 | 模块根目录运行下列示例 / Run examples at module root | 正常退出 0，日志可数出两次计划、两次行动、一次 echo，stdout 符合示例。 / Exit 0 with two plans, two actions, one echo and matching stdout. |
| AC-008 | `go test ./...` 及交接 / Regression and handoff | 测试退出 0，报告实际阶段、工具数、退出码及构造、Generate、GetAvailableTools、Execute 契约。 / Tests exit 0. Report observed stages, executions, exit codes and all four contracts. |

### 具体用例与输出 / Concrete Test Cases and Output

AC-007 · `go run ./cmd/claw` 的完整标准输出 / Full default stdout

```text
tiny-claw-go 启动
你好，tiny-claw-go
```

`go run ./cmd/claw ""` 仅输出启动行。追加多个参数时以空格连接，保留参数内引号及换行。  
An empty argument leaves only the startup line. Multiple arguments join with spaces, preserving embedded quotes and newlines.

## Assumptions / 假设

沿用 github.com/stone/tiny-claw-go。演示始终注册 echo，故可按工具是否为空区分请求。  
Keep the existing module. The demo always registers echo so its mock can distinguish stages by tool availability.

## 治理与回退 / Governance and rollback

项目准则仍是模板。按获批范围保持既有接口边界、隔离执行权、行为变更先写失败测试。若出现误执行或输出回归，停止交付，按 P2、P1 逆序回退。  
The constitution is a template. Preserve approved boundaries, isolate execution and require failing tests first. Block delivery on unintended calls or output regressions and revert P2 before P1.

## 非目标 / Out of Scope

不接真实 SDK，不实现 Bash，不更名模块，不添加命令行开关，不评估模型内部推理。  
No live SDK, Bash implementation, module rename, new CLI flag or evaluation of private reasoning.

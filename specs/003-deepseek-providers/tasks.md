---
description: "DeepSeek 双协议任务 / Dual-protocol tasks"
---

# Tasks / 第 04 步任务清单

**规格 / Spec** [spec.md](./spec.md) · **技术方案 / Plan** [plan.md](./plan.md) · **任务 / Tasks** [tasks.md](./tasks.md)  
**基线版本 / Baseline Version** PLAN-v1.1 · **日期 / Date / Created** 2026-12-15  
**状态 / Status** 待审核 / Awaiting Review  

## Format & Path Conventions / 格式与路径

2026-12-15 初版。模块根相对路径。各任务点数按规划、编码、验证 40/5/55 分配。每个实现任务的先行失败和通过记录均须绑定同一组断言。  
Initial inventory. Module-relative paths. Split each estimate 40/5/55 across design, code and verification. Preserve assertions from RED to GREEN.

## Dependencies & Execution Order / 依赖顺序

T001 → T002 → P1 审核合入 / review and integrate → T003 → T004 → P2 审核合入 / review and integrate → T005 → T006 → P3 审核合入与收敛 / review, integrate and converge → T007。

## Phase 1: Setup / 准备

复用当前项目与第 03 步工作区，不重新初始化。 / Reuse the Step 03 workspace without reinitialization.

## Phase 2: Foundational / 共同前提

保护现有接口、测试及本地配置。隔离副本排除 config.local.yaml，自动测试用本地 HTTP 服务和假凭证，显式清理继承的模型配置。 / Protect interfaces, tests and local configuration. Exclude config.local.yaml from copies. Use local HTTP fixtures, fake credentials and isolated environments.

## Phase 3: User Story 1 — OpenAI (P1, MVP)

### Tests First / 测试先行

- [X] T001 [US1] 新建 `internal/provider/openai_test.go`，验证两轮 Chat Completions / Exercise two Chat Completions turns.
  - PLAN-001 · Dependencies: none · AC-001, AC-002, AC-005 · 16 点 / points · 100–180 test lines.
  - 校验路径、模型、显式认证与假环境隔离、角色、工具结构、空工具省略、禁用思考、文本与两个调用及按 ID 回传。覆盖空 choices、非法 JSON、取消和脱敏错误。 / Check request shape, isolated authentication, thinking off, two calls and results, empty choices, invalid JSON, cancellation and redaction.
  - `go test ./internal/provider -run OpenAI` 记录缺少新入口。测试定义完整后才允许 T002 的签名步骤。 / Record the missing entry point. Complete assertions before T002.

### Implementation / 实现

- [X] T002 [US1] 实现 `internal/provider/openai.go`，同步 `go.mod`、`go.sum` / Add the OpenAI adapter and pin its SDK.
  - PLAN-001 · Dependencies: T001 · AC-001, AC-002, AC-005 · 16 点 / points · 80–130 production lines plus module metadata.
  - 先以最小构造和临时错误返回取得可编译 RED。再接入 v3.30.0，保留 Message.Content、Message.ToolCalls、Message.ToolCallID、ToolCall.Arguments 和完整 ToolDefinition.InputSchema。 / Capture behavioral RED with an error-only skeleton before wiring the service and mapping all fields.
  - `go test ./internal/provider -run OpenAI` 同断言通过，临时返回已删除，模块增量仅含所需依赖。 / Require GREEN with no stub or unrelated dependency.

## Phase 4: User Story 2 — Anthropic (P2)

### Tests First / 测试先行

- [X] T003 [US2] 新建 `internal/provider/anthropic_test.go`，验证 Messages 协议 / Test Messages requests and replies.
  - PLAN-002 · Dependencies: T002 · AC-003, AC-004, AC-005 · 17 点 / points · 100–180 test lines.
  - 检查前缀、认证隔离、顶层 system、模型、完整及空工具、禁用思考、交错文本与两次调用、同一 user 内两个关联结果、无效内容、请求错误与取消。 / Check prefix, credential isolation, system, model, tools, thinking off, mixed blocks, grouped results and failures.
  - `go test ./internal/provider -run Anthropic` 记录入口缺失，确认断言完成。 / Record missing API and complete assertions.

### Implementation / 实现

- [X] T004 [US2] 实现 `internal/provider/anthropic.go`，同步 `go.mod`、`go.sum` / Add the Anthropic adapter and pin its SDK.
  - PLAN-002 · Dependencies: T003 · AC-003, AC-004, AC-005 · 17 点 / points · 95–150 production lines plus module metadata.
  - 先取可编译骨架行为 RED，再接入 v1.30.0，按顺序转换 Message.Content、Message.ToolCalls、ToolCall.Arguments、ToolDefinition.InputSchema，并用 Message.ToolCallID 组织同批结果。 / Obtain behavioral RED first. Preserve public text and schema, map ordered calls and group results by ID.
  - `go test ./internal/provider -run Anthropic` 同断言通过，保留 P1 依赖，清除临时返回。 / Require GREEN without a stub or loss of P1 dependencies.

## Phase 5: User Story 3 — CLI (P3)

### Tests First / 测试先行

- [X] T005 [US3] 扩展 `cmd/claw/main_test.go`，以子进程核对模式和天气闭环 / Exercise CLI modes and weather exchanges.
  - PLAN-003 · Dependencies: T002, T004 · AC-006, AC-007, AC-008 · 14 点 / points · 80–140 test lines.
  - 覆盖仅密钥仍离线、非法协议、缺密钥、模型与路径覆盖、默认提问、自定义提示、缺 city、两个协议返回模拟天气。断言 exit、stdout、stderr、工具 ID 和调用数。 / Cover offline defaults, invalid settings, overrides, prompts, city validation and correlated tool results across both protocols.
  - `go test ./cmd/claw` 记录旧入口显式选择联网仍执行 echo 的失败。 / Capture RED when the old CLI ignores online selection.

### Implementation / 实现

- [X] T006 [US3] 在 `cmd/claw/main.go` 接入配置和天气工具，在 `cmd/claw/main_test.go` 补默认值断言 / Wire modes and weather, verify defaults without sending traffic.
  - PLAN-003 · Dependencies: T002, T004, T005 · AC-006, AC-007, AC-008 · 14 点 / points · 55–100 production + 10–20 test lines.
  - 离线链路保持不变。联网模式显式选择协议，按规格取值，关闭规划，检查 city，标识模拟结果，错误脱敏。 / Preserve offline behavior. Select protocol, disable extra planning online, validate city, label simulated results and redact errors.
  - `go test ./cmd/claw` 通过。每种协议的成功脚本均两次 Action、一次工具、零 Thinking，退出 0。 / Require two actions, one tool, no planning and exit zero per local success case.

## Phase 6: Polish & Cross-Cutting Concerns / 最终验收

- [X] T007 从模块根核验 `cmd/claw/main.go` 与 `internal/provider/`，只读交接 / Verify the CLI and providers without code edits.
  - PLAN-003 · Dependencies: T006 · AC-007, AC-008 · 6 点 / points · 0 changed lines.
  - Controller 执行 plan.md 中唯一一组 final_acceptance_checks。记录 `go test ./...`、`go run ./cmd/claw`、本地双协议证据及真实调用状态。 / Record regression, offline run, both local transcripts and distinct live status.
  - 默认演示与全包测试退出 0。交接三个环境变量及本地 YAML 密钥配置、两套协议的结果及未验证事项，不输出凭证。 / Require both exits zero. Report settings, protocol outcomes and limitations without secrets.

## Implementation Strategy & Parallelism / 策略与并行

两个适配器共享模块文件，CLI 依赖两个入口。按段串行，先交付可独立测试的 OpenAI 适配器。 / Serialize the shared module edits and dependent CLI. Start with the independently testable OpenAI adapter.

## Final Validation Checklist / 最终验证清单

复核 RED 在实际行为实现之前、授权路径和依赖不漂移、旧测试仍有效、gofmt 无差异、聚焦验证通过、最终证据不重复且不含密钥。  
Check RED precedes behavior, scope and dependencies match, prior tests remain effective, formatting is clean and evidence is unique and redacted.

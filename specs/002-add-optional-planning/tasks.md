---
description: "第 03 步可选规划 / Optional planning"
---

# Tasks / 任务清单

**规格 / Spec** [spec.md](./spec.md) · **技术方案 / Plan** [plan.md](./plan.md) · **任务 / Tasks** [tasks.md](./tasks.md)  
**基线版本 / Baseline Version** PLAN-v1  
**日期 / Date / Created** 2026-12-15  
**状态 / Status** 待审核 / Awaiting Review  

## Format & Path Conventions / 格式与路径

2026-12-15 初版。T### 为固定编号，US 表示故事。路径相对模块根目录。每项预算按规划、编码、验证 40/5/55 分配，单位为点。  
Initial inventory. Stable IDs, story tags and module-relative paths. Each budget splits points across design, code and verification at 40/5/55.

## Dependencies & Execution Order / 依赖顺序

T001 → T002 → T003 → P1 审核 / review → T004 → T005 → P2 审核与获准集成 / review and approved integration → 收敛 / convergence → T006。

## Phase 1: Setup / 准备

复用现有模块，无初始化工作。 / Reuse the existing module without setup changes.

## Phase 2: Foundational / 前置条件

每段开始前核对授权、独立快照和受保护测试，不新增基础组件。 / Verify authorization, isolated snapshot and protected tests before each increment. No new infrastructure.

## Phase 3: User Story 1 — 引擎 / Engine (P1, MVP)

### Tests First / 测试先行

- [X] T001 [US1] 在 `internal/engine/engine_test.go` 增加表驱动双阶段脚本 / Exercise both modes with a table-driven script.
  - PLAN-001 · Dependencies: none · AC-001, AC-002, AC-003, AC-004 · 23 点 / points, 40–80 test lines.
  - 沿用三参构造，表中记录期望模式。核对 nil 与实际工具定义、逐轮计划、空正文、夹带调用和 ID、完整行动、一次执行及观察。 / Use the current constructor. Check tool arguments, per-round text projection, empty content, ignored calls and IDs, full actions, one execution and feedback.
  - `go test ./internal/engine -run TestOptionalPlanning`。开启行首次收到工具而失败，关闭行通过，保存输出。 / Capture RED on unexpected tools in the first enabled request and a passing disabled case.

- [X] T002 [US1] 在 `internal/engine/engine_test.go` 注入两阶段错误 / Inject errors at both stages.
  - PLAN-001 · Dependencies: T001 · AC-005 · 12 点 / points, 15–30 test lines.
  - 核对阶段、errors.Is、请求终止点及零执行。 / Assert stage, cause, stop point and zero dispatch.
  - `go test ./internal/engine -run TestPlanningStageErrors`。记录缺少规划或 Action 标签的行为失败，编译失败不计。 / Capture missing planning or Action label, excluding build failures.

### Implementation / 实现

- [X] T003 [US1] 修改 `internal/engine/loop.go`，同步迁移 `internal/engine/engine_test.go` 与 `cmd/claw/main.go` 的必传参数 / Implement the loop and migrate callers atomically to keep builds valid.
  - PLAN-001 · Dependencies: T001, T002 · AC-001, AC-002, AC-003, AC-004, AC-005 · 25 点 / points, 20–45 production + 5–10 test lines.
  - 接入 AgentEngine.EnableThinking，按表传值，旧调用暂传 false。按 plan.md 契约仅复制 Message.Content 到新 assistant 消息，丢弃计划 Message.ToolCalls、Message.ToolCallID。保留 Action 与 Observation、取消、上限、阶段日志及错误链。 / Wire the flag and copy only nonempty plan text. Preserve action dispatch, feedback, cancellation, cap, stage markers and causes.
  - `go test ./internal/engine` 和 / and `go test ./cmd/claw -run '^$'`。原断言保留，两项退出 0 后提交审核证据。 / Preserve assertions and supply both successful exits for review.

## Phase 4: User Story 2 — 离线演示 / Offline demo (P2)

### Tests First / 测试先行

- [X] T004 [US2] 在 `cmd/claw/main_test.go` 检查 Mock 与输出 / Check mock behavior and streams.
  - PLAN-002 · Dependencies: T003 · AC-006, AC-007 · 14 点 / points, 27–54 test lines.
  - 穿插两次计划，行动传 echo 定义，替换观察为 changed。保留参数样本，分别检查 stderr 阶段、公开计划、一次 echo 和原 stdout。 / Interleave plans and defined actions, substitute changed and check streams separately across existing inputs.
  - `go test ./cmd/claw -run 'TestMockUsesObservation|TestCLIInputs'`。记录 nil 请求错误地产生调用或缺失规划日志的 RED。 / Capture unexpected dispatch or missing plan markers.

### Implementation / 实现

- [X] T005 [US2] 更新 `cmd/claw/main.go` 和 `cmd/claw/main_test.go`，接入 Mock 计数及直接断言 / Enable planning and assert the new mock counter.
  - PLAN-002 · Dependencies: T004 · AC-006, AC-007 · 16 点 / points, 15–30 production + 3–6 test lines.
  - 开关传 true，空工具只给公开计划，有定义才增加实例计数。首次 echo，第二次读取匹配 ID 的结果。 / Enable the flag. Only defined actions advance the counter. Echo once and read the correlated observation.
  - `go test ./cmd/claw` 通过，直接断言行动数为 2。 / Require a passing package and action count two.

## Phase 5: Polish & Cross-Cutting Concerns / 统一验收

- [X] T006 核验 `cmd/claw/main.go` 演示及模块回归，只读交接 / Verify the demo and module, then report without code changes.
  - PLAN-002 · Dependencies: T005 · AC-007, AC-008 · 10 点 / points, 0 lines.
  - Controller 按 plan.md 的 final_acceptance_checks 执行 `go test ./...` 与 `go run ./cmd/claw`。记录快照、命令、实际阶段、工具次数、stdout、退出码并交接四个接口。 / Record snapshot, commands, stages, executions, stdout, exits and four contracts.
  - 两项退出 0、计数 2/2/1、输出匹配才可提交最终审核。 / Require successful exits, counts 2/2/1 and matching output before final review.

## Implementation Strategy & Parallelism / 实施与并行

US1 共享测试文件，US2 依赖其构造签名。两者均串行，每次仅授权当前段。 / Shared test edits and the constructor dependency require serial execution with separate approvals.

## Final Validation Checklist / 最终验证清单

交接前核对失败证据先于实现、依赖满足、范围及原断言未变、修改文件 gofmt 无差异、聚焦检查通过、统一验收证据齐备。  
Check RED before implementation, dependencies, scope, protected assertions, clean gofmt output, focused checks and one final evidence set.

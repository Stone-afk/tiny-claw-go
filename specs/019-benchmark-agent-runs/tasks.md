# 自动评测任务清单

STON-89 · v1 · [需求](spec.md) · [实现方案](plan.md) · [验收](quickstart.md)

## Phase 1 · 准备

- [ ] T001 在独立工作树核对规格提交、`go.mod`、`internal/engine/loop.go`、`internal/observability/tracker.go` 和 `internal/observability/trace.go`，确认具备第 18、19 讲能力，排除无关本地历史。

## Phase 2 · 通用评测器

- [ ] T002 在 `internal/eval/benchmark.go` 定义 [data-model.md](data-model.md) 的 TestCase.ID、TestCase.Name、TestCase.Setup、TestCase.TaskPrompt、TestCase.Validate、TestCase.MaxTurns、TestCase.Timeout 以及 TestResult.ID、TestResult.Passed、TestResult.DurationMs、TestResult.TotalCostCNY 和诊断字段。
- [ ] T003 在 `internal/eval/benchmark.go` 实现按序 RunSuite 与每题独立生命周期，注入工厂，创建私有目录、会话、CostTracker 和根目录工具，接入 Handle → Run，统一关闭资源并汇总。覆盖 FR-001 至 FR-003。

## Phase 3 · US1 按交卷判分（P1）

目标为 SC-001。单独运行 TestBenchmarkSuite，核对 2/2 和 1/2 的逐题结果。

- [ ] T004 [P] [US1] 在 `internal/eval/benchmark_test.go` 编写 TestBenchmarkSuite，固定每次 Usage，让假模型调用真实文件工具。另一路仅宣称改好配置，断言首题失败、次题通过及总分变化。
- [ ] T005 [P] [US1] 在 `internal/eval/cases_test.go` 覆盖配置仅排版变化、错误键、无效 JSON、篡改其余字段，以及测试缺失、空跑、跳过、恒成功、编译失败和有效断言。
- [ ] T006 [US1] 在 `internal/eval/cases.go` 写入两题可信初始材料，声明允许修改的文件及提示词，按 FR-004 解析并比较完整配置对象。
- [ ] T007 [US1] 在 `internal/eval/cases.go` 核验原始乘法实现和测试源码，运行原版及只改错实现的临时副本。匹配具名测试事件并区分断言失败与基础设施故障，回收副本，保留原交卷。

## Phase 4 · US2 隔离、限额与复查（P1）

目标为 SC-002、SC-003 及 SC-004 的追踪部分。独立重跑同题并注入各阶段失败，核对请求次数、费用和追踪。

- [ ] T008 [P] [US2] 在 `internal/eval/benchmark_test.go` 覆盖空集、同号连跑、越界写、准备或工厂出错、模型中途失败、1 轮超限、取消与下一题继续。复算两组已知费用并核对缺用量、缺报价及真实追踪。
- [ ] T009 [P] [US2] 在 `internal/eval/cases_test.go` 覆盖非零退出码、过长输出、判卷超时及进程回收，验证错误副本的命令异常不能得分，凭据不传入子进程。
- [ ] T010 [US2] 在 `internal/eval/benchmark.go` 按 [data-model.md](data-model.md) 落实 TestCase.MaxTurns 和 TestCase.Timeout，按 [plan.md](plan.md) 限制工具可写范围。按 FR-005、FR-006 在所有出口记录 TestResult.DurationMs、TestResult.TotalCostCNY、失败阶段和实际追踪位置。
- [ ] T011 [US2] 在 `internal/eval/cases.go` 为判卷命令固定 Dir 和参数，限制环境与摘要，绑定取消并收回进程，保留退出状态和本次断言。

## Phase 5 · US3 模型与命令入口（P2）

目标为 SC-004 及 FR-007。用本地替身检查新增题和两类协议，离线演示独立通过，缺凭据和部分失败返回非零。

- [ ] T012 [P] [US3] 在 `cmd/bench/main_test.go` 验证模型选择、缺凭据、无效配置、离线仅限内置题且无外部请求、空集展示和 1/2 时命令非零退出，检查输出脱敏。
- [ ] T013 [P] [US3] 在 `internal/eval/benchmark_test.go` 注入新题与新工厂，验证无需题号分支即可按新提示执行，核对该题专属判卷结果。
- [ ] T014 [US3] 在 `cmd/bench/main.go` 按 [contracts/bench.md](contracts/bench.md) 连接环境配置、真实 Provider 工厂、显式离线两题、信号取消、报告和退出码，保留 `cmd/claw/main.go` 原行为。

## Phase 6 · 回归与交接

- [ ] T015 按 `specs/019-benchmark-agent-runs/quickstart.md` 从模块根执行竞态测试、构建、离线演示和命令回归。记录两组实测成绩、费用复算、线上配置、失败断言及脱敏追踪，声明真实模型未采样。
- [ ] T016 核对 `internal/eval/` 和 `cmd/bench/` 净变更，排除二进制、交卷、凭据和无关历史。交付候选提交与 Tree，安排两位 QA 同版独测和交叉复验，证据回本单。

## Dependencies & Execution Order

T001 → T002 → T003 → US1 → US2 → US3 → T015 → T016。各故事先写测试，检查反例能揭示缺失行为后补实现。先以 US1 获得可验证的判分结果，再补全失败路径和入口，三个故事均须交付。

## Parallel Examples

US1 的 T004 与 T005、US2 的 T008 与 T009、US3 的 T012 与 T013 各自可并行。不同故事改同一测试文件时依上述顺序执行。QA-01 独测用户流程与回归，QA-02 独测边界与异常，双方核对同一 Tree 后交换复验。遇到失败直接交原开发，换版后重新核对。

## Implementation Strategy

复用已有执行与观测接口，按故事形成小步可测增量。开发与 QA 各用自己的工作树。该小需求免安全审计。技术审核通过后再进行交付推送，保留创建人的合并权。

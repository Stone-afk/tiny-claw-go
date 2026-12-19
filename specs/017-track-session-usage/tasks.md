# 会话的模型用量与耗时 · 开发任务

STON-87 · v1 · [需求](spec.md) · [方案](plan.md) · [接口](contracts/usage.md)

## Phase 1 · 准备

- [ ] T001 在独立工作树确认规格提交的父提交为 `987beae`，对照 `internal/provider/interface.go`、`internal/engine/loop.go` 与 `cmd/claw/reporter.go` 核实主子调用点及会话创建顺序。

## Phase 2 · 消息兼容

- [ ] T002 在 `internal/schema/message_test.go` 覆盖旧消息无新增键、新消息携带用量、文本与工具调用往返一致。
- [ ] T003 在 `internal/schema/message.go` 定义可选用量，遵循 [data-model.md](data-model.md) 的 `Message.Usage`、`Usage.PromptTokens` 和 `Usage.CompletionTokens`。

## Phase 3 · US1 逐笔核账（P1）

独立验收 SC-001、SC-004。以两轮查询为首个可运行版本，输出两笔耗时和完整精度的合计。

- [ ] T004 [P] [US1] 在 `internal/provider/openai_test.go` 与 `internal/provider/anthropic_test.go` 用本地响应验证输入输出方向、文本与工具调用共存、单边零值及历史用量不回送。
- [ ] T005 [P] [US1] 在 `internal/observability/tracker_test.go` 编写 `TestCostTrackerTimeQuery`，关闭 Thinking，检查上下文、工具、回执 ID、原回答、调用次数及工具暂停时的事件顺序。核对 100/20 和 180/10 两笔及合计 280/30、0.0000465 元，误差不超过 1e-12 元。
- [ ] T006 [P] [US1] 在 `cmd/claw/main_test.go` 用本地服务验证已报价模型的逐笔计量、唯一汇总、标准输出与私密标记隔离。
- [ ] T007 [P] [US1] 在 `internal/provider/openai.go` 和 `internal/provider/anthropic.go` 按契约映射两种响应，用 [data-model.md](data-model.md) 的 `Message.Usage`、`Usage.PromptTokens`、`Usage.CompletionTokens` 保持缺失语义。
- [ ] T008 [P] [US1] 在 `internal/context/session.go` 实现 `RecordUsage` 和带读锁的 `UsageSnapshot`，遵循 [data-model.md](data-model.md) 的 `Totals.PromptTokens`、`Totals.CompletionTokens`、`Totals.CNY` 与 `Totals.Unpriced`。
- [ ] T009 [US1] 在 `internal/observability/tracker.go` 实现透明的 `CostTracker.Generate`。按 [data-model.md](data-model.md) 的 `Call.Latency`、`Rate.Input`、`Rate.Output` 约定，只计下游请求时间，分别计算输入与输出费用，输出明细并在已绑定会话时累计。
- [ ] T010 [US1] 在 `cmd/claw/main.go` 和 `cmd/claw/reporter.go` 先取终端会话，包装模型后构建普通引擎，将同一会话交给 `Handle`，结束时把合计写入 stderr。保留离线入口。

## Phase 4 · US2 账单缺口（P1）

独立验收 SC-002。向已有余额的会话逐次输入异常结果，每次对比前后快照、诊断和原返回值。

- [ ] T011 [P] [US2] 在 `internal/provider/openai_test.go` 和 `internal/provider/anthropic_test.go` 覆盖计数缺失、双零、负值与原有文本和工具兼容性。
- [ ] T012 [P] [US2] 在 `internal/observability/tracker_test.go` 验证未知模型、混合报价、缺用量、空回复、无会话、取消和带回复的失败，断言指针及错误原样返回。
- [ ] T013 [P] [US2] 在 `cmd/claw/main_test.go` 检查缺报价、缺用量、任务中途失败的提示与已知合计，核对原退出结果。
- [ ] T014 [US2] 在 `internal/observability/tracker.go` 依照 [data-model.md](data-model.md) 的 `Call.Status` 分流请求结果，仅成功且用量有效时调用记账方法。在 `cmd/claw/reporter.go` 标注缺口与教学估算范围。

## Phase 5 · US3 并发归属（P2）

独立验收 SC-003。并发运行两个不同会话，并让其中一个委派真实子任务。对照各自下游请求记录逐笔求和。

- [ ] T015 [P] [US3] 在 `internal/context/session_test.go` 并发写入并读取快照，验证同一快照各项一致、返回值独立、两个会话互不串账。
- [ ] T016 [P] [US3] 在 `internal/observability/tracker_test.go` 用两个专属包装器并发请求，核对不同计数与费用。另测开启 Thinking 后按实际请求数计量且旧历史不重复累计。
- [ ] T017 [P] [US3] 在 `cmd/claw/subagent_test.go` 覆盖真实计划模式装配与 `RunSub`，验证子请求恰记一次，子私有正文未进入主历史和计量输出。
- [ ] T018 [US3] 在 `cmd/claw/main.go` 将同一已包装模型传入 `withPlanEngine`，主子共用该引擎，保留子任务原有的只读权限与资源释放顺序。核对 `internal/context/session.go` 中所有累计访问使用同一把锁。

## Phase 6 · 集成与交接

- [ ] T019 按 `specs/017-track-session-usage/quickstart.md` 在模块根运行 `go test -race ./internal/observability ./internal/context ./internal/provider` 和 `go build ./cmd/claw`，再执行列出的回归及明细测试。
- [ ] T020 核对 `git diff --check`、待交付文件及候选提交与 Tree，排除构建物、配置和无关改动。回报命令结果、两行含耗时账单、三项合计及 `internal/engine/loop.go` 的 `(*AgentEngine).Run` 关联点。

## Dependencies & Execution Order

T001 → T002–003 → US1 → US2 与 US3 → T019–020。各组先用测试复现缺口，再补实现。US2 与 US3 的独立验证互不依赖，修改同一文件时顺序执行。

## Parallel Examples

- US1 可并行准备 T004、T005、T006，随后 T007 和 T008 可独立完成。
- US2 的协议、包装器、终端反例可分别准备（T011–013）。
- US3 的快照、并发请求、委派验证可分别准备（T015–017）。

## Implementation Strategy

先核对一次查询的两行账单，再验证缺失与失败，最后以真实委派与并发场景复验。使用同一候选 Tree 做流程回归和异常反例的独立测试与交叉复验。

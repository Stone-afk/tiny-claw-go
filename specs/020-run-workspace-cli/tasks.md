# Tasks · 在指定工作区执行终端任务

STON-90 v1 · [需求](spec.md) · [方案](plan.md) · [契约](contracts/cli.md) · [验收](quickstart.md)

## Phase 1 · 基线

- [ ] T001 在个人独立 worktree 核对规格提交的父提交为 `ef858f4`，检查 `go.mod`、`cmd/bench/main.go`、`cmd/claw/main.go` 和现有测试，确认提交历史只包含本需求及上游基线。

## Phase 2 · 共用边界

- [ ] T002 在 `cmd/claw/main.go` 明确 run 与 main 的职责，预留上下文、输出、Provider 工厂和命令工具注入点。生产默认工厂不得引用测试脚本。

## Phase 3 · US1 任意终端任务（P1）

先以两个不同任务验证原文、参数默认值和实际工作目录，独立核对无效输入不触发模型。对应 FR-001、FR-002、FR-006 和 SC-001。

- [ ] T003 [P] [US1] 在 `cmd/claw/main_test.go` 先覆盖缺失及空白任务、含空格路径、不存在或非目录、指定会话、缺配置和非计数任务。迁移旧入口断言，保留演示辅助函数及协议、脱敏、资源清理回归。
- [ ] T004 [P] [US1] 在 `cmd/claw/reporter.go` 分流回答、工具进度和失败诊断，按 [data-model.md](data-model.md) 的 `Session.totals` 输出会话范围、Token、人民币估算与缺项。
- [ ] T005 [US1] 在 `cmd/claw/main.go` 按 [data-model.md](data-model.md) 的 `Task.prompt`、`Task.dir`、`Task.session` 解析参数、验证目录、适配用法和退出码，按契约读取真实模型配置。
- [ ] T006 [US1] 在 `cmd/claw/main.go` 依次装配同一 Session、Tracker、四工具主 Registry、Engine 和 Reporter，关闭 Thinking、开启 Plan Mode，调用一次 Handle 并在所有返回路径清理资源。回跑 T003。

## Phase 4 · US2 实际修复验证（P1）

独立运行 `TestCLICounterRepair` 核对修前竞争、修后恰为 1000、勾选时序、用量和单份追踪。对应 FR-003、FR-004、FR-006 和 SC-002、SC-004。

- [ ] T007 [P] [US2] 在 `cmd/claw/counter_test.go` 先定义 TestCLICounterRepair 的临时模块与验证断言，生成独立的 go.mod、count.go 和 count_test.go，保留修前测试内容用于复核。
- [ ] T008 [P] [US2] 在 `cmd/claw/fixture_test.go` 验证额外命令、参数拼接和越界不会执行，再实现仅枚举文件和固定竞态测试的限时工具。按 [data-model.md](data-model.md) 的 `Repair.before` 和 `Repair.after` 记录真实退出码与诊断，禁止修改生产命令限制。
- [ ] T009 [US2] 在 `cmd/claw/counter_test.go` 接入按工具回执前进的脚本 Provider、真实引擎和有路径边界的文件工具，用八次工具调用完成探索、建档、初测、唯一修复、复测和勾选，随后直接答复。增加复测失败不勾选的对照。
- [ ] T010 [US2] 在 `cmd/claw/counter_test.go` 回读文件与测试断言，复算账单，并按 [data-model.md](data-model.md) 的 `Run.trace` 校验新增 JSON 数量、各层时间、状态和调用顺序。保留脱敏实测摘要。

## Phase 5 · US3 恢复和失败（P2）

独立验证原计划未被覆盖、历史不污染新进程、失败有完整记录。对应 FR-005、FR-006 和 SC-003、SC-004。

- [ ] T011 [P] [US3] 在 `cmd/claw/resume_test.go` 预置人工计划和部分完成的待办，换新会话管理器与模型，按 [data-model.md](data-model.md) 的 `Progress.plan` 和 `Progress.todo` 验证先读后续做、没有覆盖调用、账单独立。
- [ ] T012 [P] [US3] 在 `internal/engine/session_test.go` 覆盖工作记忆窗口切入工具回执和助手消息，验证请求配对、历史未变、预算有效。仅复现问题时修正 `internal/engine/loop.go` 的请求副本或 `internal/context/session.go` 的切片。
- [ ] T013 [US3] 在 `cmd/claw/resume_test.go` 注入运行中请求失败，核对非零退出、已有费用以及唯一闭合的失败追踪。按需修正 `cmd/claw/main.go` 的收尾逻辑，保持引擎为唯一导出方。

## Phase 6 · 回归与交接

- [ ] T014 按 `specs/020-run-workspace-cli/quickstart.md` 运行专项、`go test -race -count=1 ./cmd/claw ./internal/engine`、`go build ./cmd/claw` 和离线 bench。核对两题全通过及零付费请求，检查变更范围。
- [ ] T015 依据 `specs/020-run-workspace-cli/contracts/cli.md` 在 STON-90 交接参数、配置名、调用方式、目录、前后实测、账单与 Trace 样例、第 22 讲复用点、候选提交和 Tree。两位 QA 各自独立核对同版，分别验流程回归与边界异常，再互换证据双向复验。对应 FR-007、SC-005。

## 依赖与实施顺序

T001 → T002 → US1 → US2 与 US3 → T014 → T015。先跑通 US1 的最小入口。US1 的 T003 与 T004、US2 的 T007 与 T008、US3 的 T011 与 T012 可分别并行。共享文件上的变更串行集成，按验收指南逐个验证故事，最终以同一候选复验。

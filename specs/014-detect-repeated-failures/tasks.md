# Tasks · 重复失败时提醒换方案

STON-84 · 第 15 讲 · v1 · [需求](spec.md) · [方案](plan.md) · 代码路径相对仓库根目录，文档路径相对本目录。

## 第一阶段 · 准备

- [ ] T001 在独立 Git worktree 核实交接提交与 `go.mod`。核对 `spec.md`、`plan.md`、`tasks.md` 均为 v1，已有 `internal/context/recovery.go` 和 `internal/engine/recovery_test.go`。

## 第二阶段 · 既有约束

- [ ] T002 对照 `contracts/reminder.md` 检查 `internal/engine/loop.go` 的调用、预览、汇合及会话写入点。核对 `internal/engine/loop_test.go` 中取消、无效批次及工具上限的退出行为。

## 第三阶段 · US1 缺失文件（P1）

独立验收 AC-01、AC-02。脚本需要真正收到唯一提醒才报告缺失文件。

- [ ] T003 [P] [US1] 在 `internal/engine/reminder_test.go` 写 `TestReminder`。用真实读取工具、`t.TempDir()` 和缺失的 `missing.txt` 验证三次不同 ID、三条原错误和路径建议、提醒位置与终答。另测第 4 次、任意成功重置、换工具、换参数及等价 JSON 的不同空格和字段顺序（FR-001 至 FR-003）。
- [ ] T004 [US1] 在 `internal/engine/reminder.go` 实现 `ReminderInjector.CheckAndInject`，按 `data-model.md` 的 `ToolCall.Name`、`ToolCall.Arguments`、`ToolResult.IsError`、`ReminderInjector.failures` 计数。注释说明等价 JSON 的比较方法。按 `data-model.md` 的 `Message.Role`、`Message.Content`、`Message.ToolCallID` 构造提醒。
- [ ] T005 [US1] 在 `internal/engine/loop.go` 为每个 Run 创建局部计数器。沿用整个批次的索引，按 `data-model.md` 的 `ToolResult.Output`、`ToolResult.IsError`、`ToolCall.ID` 保留原始结果、预览及恢复提示。先写入助手和全部配对结果，再按顺序检查各项并追加提醒（FR-003、FR-004）。

## 第四阶段 · US2 整批观察与任务隔离（P1）

独立验收 AC-03 至 AC-05。请求顺序决定统计顺序，交错执行的两个任务各自累计。

- [ ] T006 [P] [US2] 在 `internal/engine/reminder_test.go` 写 `TestReminderAcrossBatch`。用同步信号控制第二项先完成，验证 A/B/A/A、第二位重复失败、成功位于阈值前后及同批多键触发。对完整历史和下一次请求逐项比较顺序及配对（FR-001、FR-002、FR-004）。
- [ ] T007 [US2] 在 `internal/engine/reminder_test.go` 为上述测试增加同引擎两会话交错运行和同会话再次运行。验证各自第 3 次才新增提醒，单独任务的成功不能清除另一任务的失败记录。检查 `internal/engine/loop.go` 只有汇合后才访问失败表，中断批次不留半组消息（FR-002、FR-004）。

## 第五阶段 · US3 行动轮数（P1）

独立验收 AC-06、AC-07。上限四轮时能继续第四次尝试，随后没有任何额外模型请求。

- [ ] T008 [P] [US3] 在 `internal/engine/turn_limit_test.go` 写 `TestRunTurnLimit`。对忽略提醒的脚本断言思考开关下的请求数、末批历史、单轮多项、末轮终答、取消、默认值与原工具上限的区别（FR-005、FR-006）。
- [ ] T009 [US3] 在 `internal/engine/loop.go` 按 `data-model.md` 的 `AgentEngine.MaxTurns` 配置轮数。在轮首取消检查后、思考前检查上限。按 `contracts/reminder.md` 返回可用 `errors.Is` 判断的 `ErrTurnLimit`，保留其他已有停止原因（FR-005、FR-006）。

## 第六阶段 · 回归与交接

- [ ] T010 按 `quickstart.md` 先执行指定竞态测试，再跑全包测试。核对 SC-01 至 SC-03，在 STON-84 回传候选提交、Tree SHA、实际请求次数、测试证据和 `contracts/reminder.md` 中第 16 讲执行前后的干预边界（FR-006）。

## 依赖和顺序

T001 → T002。T003 → T004 → T005 先验证缺文件的最小流程，随后 T006 → T007 验证整批和隔离。T008 可与 T003 或 T006 并行编写，T009 在 T005 和 T008 后集成。T007、T009 均通过再执行 T010。

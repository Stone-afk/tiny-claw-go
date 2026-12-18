# Implementation Plan · 重复失败时提醒换方案

STON-84 · 第 15 讲 · v1 · 2026-12-18 · `agent/lead/ston-84` · [需求](spec.md) · 基线 `c4ab4854d798d817b5dedddfc43915722cdaecde`

## Summary

每次 Run 自持失败表，批次汇合后统一处理原始结果。先保留全部配对历史，再追加第三次失败的提醒。使用独立的行动轮数限制保证持续重试能停止。

## Technical Context

Go 1.25 单模块。复用 `schema.ToolCall`、`schema.ToolResult`、`session.RecoveryManager`、`Session.Append` 和现有测试替身。仅引擎内存状态，无新依赖、磁盘记录或网络请求。沿用最多八次工具调用、请求压缩及大小限制。每批按索引线性处理，失败表至多八个键。详见[取舍](research.md)与[字段约束](data-model.md)。

## Constitution Check

设计前后核对 `.specify/memory/constitution.md`，仍是未填写模板。按本单及既有回归测试约束，保留并发读取、混合批串行、配对完整性、取消和预览边界。权限审批留在下一讲。

## Project Structure

1. **识别重复失败**（FR-001 至 FR-003）。在 `internal/engine/reminder.go` 按[契约](contracts/reminder.md)实现 `ReminderInjector.CheckAndInject`。以工具名和原始参数字符串组成可比较的结构键。注释说明等价 JSON 的字节差异。成功清表，失败加一，仅在等于 3 时返回消息。
2. **发布完整批次**（FR-003、FR-004、FR-006）。`internal/engine/loop.go` 的 `executeBatch` 让每项写自己的原始结果槽，Reporter 仍预览原输出。保留校验、已启动调用的等待及异常返回。成功汇合后由 Run 按索引为失败项调用恢复器，与原调用 ID 配对，将助手消息和所有结果一次写入会话。之后按同序逐项观察原调用及原结果，按触发顺序追加提醒。工作协程不读写计数。
3. **限制行动轮数**（FR-005、FR-006）。在同一文件为引擎增加 `MaxTurns`，非正值默认 9。每轮恰有一次 Action，复用已有轮号。在轮首检查取消后、任何 Thinking 或 Action 请求前，若轮号大于上限，返回包装 `ErrTurnLimit` 的错误。保留最后一个允许批次的结果及提醒，末轮直接终答正常返回。
4. **验证**。在 `internal/engine/reminder_test.go`、`internal/engine/turn_limit_test.go` 补充[离线测试](quickstart.md)，以脚本实际接收的历史和请求数为准。用同步信号控制逆序完成和并发任务交错。按[任务](tasks.md)记录版本、证据及第 16 讲边界。

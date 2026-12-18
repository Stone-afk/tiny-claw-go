# 引擎契约与第 16 讲交接 · STON-84 v1

## 引擎接口

- `internal/engine/reminder.go` 提供零值可用的 `func (r *ReminderInjector) CheckAndInject(call schema.ToolCall, result schema.ToolResult) *schema.Message`。每次仅观察一对已完成的调用与结果。未触发时返回 `nil`，调用方负责按顺序追加消息。
- 示例消息为 `[SYSTEM REMINDER 警告] read_file 相同参数已失败 3 次，请换方案或报告缺少的输入。` 只写工具名、计数和固定建议，不回显参数、错误或调用 ID。
- 调用方通过 `AgentEngine.MaxTurns` 配置上限。最后一个允许的 Action 给出终答时返回成功。若其工具批正常结束、仍需下一轮，则返回可由 `errors.Is(err, engine.ErrTurnLimit)` 判定的错误，带实际上限。取消、批次失败、工具次数限制和请求大小错误沿原路径返回。

## Registry.Execute 前后

| 时机 | 可干预的行为 | 边界 |
| --- | --- | --- |
| 执行前 | 现有的取消、批次 ID 校验、工具额度检查。第 16 讲可在此匹配权限规则并等待指定人员批准。 | 拒绝、超时或取消时须在进入工具之前停止，才能保证零执行。 |
| 执行后 | 查看真实成败、预览原结果、补充恢复建议、收齐并配对结果、统计失败并提醒下一轮。 | 已有副作用不能靠提醒撤销。提醒不会隐式重跑、授予权限或拦下第四次请求。 |

本讲不新增审批链路。

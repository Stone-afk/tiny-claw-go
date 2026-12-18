# 调用与结果

STON-81 · v1 · 复用 `internal/schema/message.go`。每个批次按下标配对，避免从预览反推原始错误。

| 字段 | 约束 |
| --- | --- |
| `ToolCall.ID` | 同批非空且唯一，沿用已有预检 |
| `ToolCall.Name` | 以实际工具名选择规则，不使用显示名 |
| `ToolCall.Arguments` | 保留原始字节，记录测试样本时复制，避免复用底层数组 |
| `ToolResult.ToolCallID` | 分发保留请求编号 |
| `ToolResult.IsError` | 非零退出、超时与工具失败为真，成功为假 |
| `ToolResult.Output` | 分发提供的原始诊断或成功文本，不回写恢复建议 |
| `Message.Role` | 观察消息为 `RoleUser` |
| `Message.ToolCallID` | 原始调用编号，保持批内请求顺序 |
| `Message.Content` | 失败且命中才追加指南，保留完整原文。Reporter 的预览不参与构造 |

第 15 讲可在 `executeBatch` 的分发返回点直接获取 `call.Name`、`call.Arguments` 与原始 `result`。本次通过测试记录器交接可复现样本，无需保存全局失败记录或写入日志。

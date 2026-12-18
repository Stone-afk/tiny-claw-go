# 数据与状态 · STON-84 v1

| 字段 | 规则 |
| --- | --- |
| `ToolCall.Name`、`ToolCall.Arguments` | 完整名称及参数原始字节的不可变副本构成同一键。原文中的空格、字段顺序均有意义。 |
| `ToolCall.ID` | 只负责结果配对，沿用现有非空及批内唯一性校验。 |
| `ToolResult.IsError`、`ToolResult.Output` | 前者决定是否失败，后者供原始预览及恢复器使用。统计不依赖文案。 |
| `ReminderInjector.failures` | 每次 Run 从空表开始。失败只给该键加一，恰好等于 3 时生成一条消息。任一成功清空全部键。已生成的消息保留。 |
| `Message.Role`、`Message.ToolCallID`、`Message.Content` | 配对结果是 RoleUser，带原调用 ID、原输出和适用的救援指南。提醒也是 RoleUser，ID 为空，无工具调用，正文见[契约](contracts/reminder.md)。 |
| `AgentEngine.MaxTurns` | 启动 Run 前配置，正数为可用 Action 次数，非正数取默认 `maxToolCalls + 1`（9）。读取一次，运行中不修改共享配置。 |

同一成功间隔内每个键只触发一次。失败 A、失败 A、成功 B、失败 A 的末次计数为 1。失败 A、失败 A、失败 A、成功 B 在第三项触发，批末表为空。

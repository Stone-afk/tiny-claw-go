# STON-79 请求数据

下表描述逻辑约束，复用现有消息模型和会话。

| 字段 | 约束 |
| --- | --- |
| `Message.Role`、`Message.ToolCallID` | 都只读。仅 RoleUser 且 ToolCallID 非空的消息是工具结果。 |
| `Message.Content` | 只在达到阈值的请求副本中按角色和位置替换。有效 UTF-8 输入经截断仍有效。 |
| `Message.ToolCalls`、`ToolCall.ID`、`ToolCall.Name`、`ToolCall.Arguments` | 全部只读。调用与结果依原顺序配对。名称、原始参数与正文按字节累计。 |
| `Request.Messages` | 一份运行级系统快照加最新工作记忆。历史上限 20 条，窗口边缘沿用会话的孤立结果过滤。 |
| `Request.EstimatedBytes` | 包括标记，排除角色、标识、工具定义和编码包装。仅超过上限时拒发。 |
| `Compactor.MaxChars`、`Compactor.RetainLastMsgs` | 引擎采用正字节上限和非负保护条数，默认 3000、6。配置先于并发使用确定。保护条数大于消息数时全部处于保护区。 |

会话按既有顺序追加真实消息。准备请求只读快照。超限时丢弃本次请求副本，保留此前已记录的真实消息，不追加虚构回复。

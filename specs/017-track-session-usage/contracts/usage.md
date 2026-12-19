# Provider 和终端契约

## 兼容边界

`CostTracker` 实现 `provider.LLMProvider`，沿用 `Generate(ctx context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error)`。每次转发一次，保留上下文、历史、工具定义及 nil 语义，返回原指针和原错误。即使同时返回消息和错误，错误优先，计量不改变调用者所见结果。

| 适配器 | 输入源 | 输出源 |
|---|---|---|
| OpenAI | `response.Usage.PromptTokens` | `response.Usage.CompletionTokens` |
| Claude / Anthropic | `response.Usage.InputTokens` | `response.Usage.OutputTokens` |

保留文本与所有工具调用。缺少计数时旧消息 JSON 不增加字段，历史用量不进入下游请求。`Session.RecordUsage` 接收本次用量值与估价结果，`Session.UsageSnapshot` 在读锁内返回累计值副本。快照和日志不把会话对象暴露给外部。

## 终端

标准输出沿用原回答。标准错误流中每次请求有独立耗时和状态，有读数时列出输入、输出，有价时列出 CNY 教学估算。任务结束输出一次会话合计，缺用量或缺报价须看得出估算范围。金额至少保留七位小数。错误路径保留原错误和已有合计。禁止附带原始错误正文、提示词、工具参数、工作区路径或密钥到新增计量行。

不新增命令行参数或生产时间工具。后续 Trace 的任务根从 `(*engine.AgentEngine).Run` 进入，`CostTracker.Generate` 只覆盖一次模型等待。

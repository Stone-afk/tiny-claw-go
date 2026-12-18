# STON-79 内部接口约定

- `internal/context` 仍用包名 `session`。提供 `NewCompactor(maxChars, retainLastMsgs int)` 及方法 `Compact([]schema.Message) []schema.Message`。低于阈值允许返回只读输入，达到阈值复制消息后处理。调用及其嵌套参数只读。
- 提供一个两处共用的估算函数，如 `EstimateBytes([]schema.Message) int`。逐条求 `len(Content)`，再对每条调用加 `len(Name) + len(Arguments)`。参数按原始字节计算。
- 早期结果说明原始字节数，早期助手用折叠提示。近期截断保留两段，中间标记形如 `...[内容过长，中间 3000 字节已被系统截断]...`。只规定标记含义及数值。
- `AgentEngine` 经现有构造路径初始化可配置的请求上限，默认 3000 字节，两个入口一致。沿用原有构造签名和 `provider.LLMProvider.Generate`。无需新增命令行参数。
- 超限错误应能识别阶段、请求字节预算类型、处理后估算和上限，例如 `Action request byte budget exceeded (estimated=3102, limit=3000)`。禁止附入消息原文或参数。工具次数上限沿用已有错误。

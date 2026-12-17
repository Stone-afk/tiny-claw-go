# STON-76 调用约定

- `internal/context/session.go` 的 `(*SessionManager).GetOrCreate(id, workDir string) *Session` 原子返回同一 ID 对应的对象。导入此包时可命名为 `session`，保留标准库 `context`。
- `(*Session).Append(messages ...schema.Message)` 按传入顺序一次追加。空追加不改变时间。调用方保证嵌套数据发布后只读。
- `(*Session).GetWorkingMemory(limit int) []schema.Message` 返回独立的外层切片。仅当 `0 < limit < len(history)` 时截取末尾并连续跳过切口处 `Role == schema.RoleUser && ToolCallID != ""` 的结果。第一条其他消息终止跳过。无回填，无原地删除。
- `(*AgentEngine).Run(ctx context.Context, s *session.Session, reporter Reporter) error` 接收已追加本轮提问的会话。入口拥有整轮执行权。保持原有取消、错误返回、可选规划和空 Reporter 行为。
- 终端保留原命令与输出。飞书仍在 `POST /webhook/event` 接受经校验的文本事件，按原始聊天 ID 选择会话并回报。保留异步应答、超时、只读样例和 `Bot.Wait()`。测试用本地回调和伪发送器，不增加公网端点。

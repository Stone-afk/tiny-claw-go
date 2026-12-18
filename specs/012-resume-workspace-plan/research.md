# STON-80 设计依据

| 基线观察 | 决策与理由 |
| --- | --- |
| `internal/prompt/composer.go` 已在 `prompt.Build` 加载项目规则与技能。`internal/context` 包名为 `session`。 | 在需求指定的 `internal/context/composer.go` 组合现有结果与可选规约，避免搬迁或复制加载逻辑。 |
| `cmd/claw/main.go` 的普通模型路径只注册天气工具，旧演示会清理临时目录。 | 用显式开关在固定工作区接入受限的读、写、编辑工具。常规入口沿用原权限与行为。 |
| `read_file` 将缺失和不可读统一成失败，`write_file` 能覆盖已有内容。 | 模式开启时可提供启动时这两个文件是否存在的提示，未知时停止。内容检查和写回始终由工具完成，不凭通用错误决定覆盖。 |
| `internal/engine/loop.go` 当前先提交 Thinking，`request_budget_test.go` 和终端 mock 依赖旧下标。 | 把当轮摘要作为临时请求输入，行动完成后合并发布，按调用 ID 和相邻结果定位。避免独立思考消息破坏配对或跨轮遗留。 |
| OpenAI 适配器用 `AssistantMessage`，Anthropic 按块编码。 | 先捕获真实请求体检验空文本和关联 ID。仅对确实不符合协议的路径改动，不引入新依赖或在线模型请求。 |

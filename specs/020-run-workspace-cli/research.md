# STON-90 v1 · 基线与取舍

核对第 20 讲交付提交 `ef858f42203e7203b7b3b4eeb4764b4fbac62e60`，Tree 为 `19d4005d40ae3ca01ddc512259e11f51ce4e779b`。

| 证据 | 决策与理由 | 排除的方案 |
| --- | --- | --- |
| `cmd/claw/main.go` 缺配置时执行演示，`cmd/bench/main.go` 已按环境构建模型 | 三参数入口按 bench 的环境约定构造真实 Provider。保留兼容的本地配置读取时，环境显式配置优先，严禁从目标目录自动捡取密钥 | 位置参数和天气演示无法满足缺任务时显示用法的要求 |
| `internal/engine/loop.go` 的 Handle 追加输入，Run 延迟结束和导出 Agent.Run | CLI 调用一次 Handle，复用现有导出者 | 手工再 Append 或加第二个导出者会重复计入任务或生成两份追踪 |
| `internal/tools/bash.go` 在调用 runner 前已限制命令，`registry.go` 会净化失败输出 | 测试注入独立的 bash 工具，在测试侧记录真实进程结果，模型用对应失败回执推进 | 仅替换 runner 不能执行指定测试，放宽生产白名单会扩大权限 |
| `internal/engine/loop.go` 限 8 次工具调用，默认请求预算为 3000 字节 | 将首次路径排成 8 次调用加最终回答。必要时只对 CLI 实例调整有限的字节预算，控制诊断摘要长度 | 批处理仍按调用计数，全局调高上限会改变 bench 行为 |
| `internal/context/session.go` 已清除窗口开头的孤立回执，`composer.go` 只提供进度文件状态 | 复用快照并实际读文件。用断点测试判断是否需要给请求副本补用户起始消息 | 直接修改会话历史会污染下一轮对话和账单归属 |

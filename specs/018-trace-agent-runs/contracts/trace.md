# 工作区追踪文件契约

STON-88 · v1

- 路径为 `<WorkDir>/.claw/traces/trace_<sessionTag>_<UnixNano>.json`。用会话 ID 的 SHA-256 十六进制摘要作为安全标记，空 ID 仍要隔离不同运行。时间戳冲突时排他重试，不能截断已有文件。
- 一份 UTF-8 JSON 对应一个根对象。字段为 `name`、`start_time`、`end_time`、`duration_ms`、`attributes`、`children`。时间使用带时区及小数秒的 RFC 3339，保留可用精度。按名称与本轮调用标识查找，兄弟顺序不构成契约。
- `status` 取 `ok`、`error`、`cancelled` 或工具专用的 `intercepted`。拒绝另设 `intercepted=true`，只保留固定分类，原理由仍走原回执。
- 根以 `session_tag` 关联文件。工作区由文件位置确定，不落完整路径。阶段记录 `context_message_count`，轮次保留本轮最后一次压缩后的消息数，无请求时不伪造模型节点。
- 工具记录 `tool_name`、`call_id` 和 `args_summary`。仅取结构信息，例如参数字节数、读取是否提供路径。禁止转存参数值、动态键、命令、路径、提示词、工具输出、原始错误与拒绝文本。未注册的工具名可统一标为 `unknown`。
- 导出函数返回错误。引擎报告脱敏的失败阶段，不能用导出错误替换原模型错误、改变正常回执或导致任务重跑。

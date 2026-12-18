# 恢复建议与反馈契约

STON-81 · v1

`AnalyzeAndInject` 对命中项返回 `rawError + "\n\n[系统救援指南]: " + hint`，原文不修剪、不翻译。按工具名限定规则，仅取一条。无匹配时逐字返回。成功在引擎跳过分析。

| 工具 | 可识别的错误特征 | 建议动作 |
| --- | --- | --- |
| `edit_file` | `请重新读取文件` 或 `edit target not found` | 调用 `read_file`，从最新内容取真实旧片段 |
| `edit_file` | `请补充上下文` 或 `ambiguous edit` | 在旧片段两侧纳入足以唯一定位的相邻行 |
| 文件工具 | `no such file or directory` | 核对工作目录及文件相对路径 |
| 文件工具、`bash` | `permission denied` | 停止操作，说明缺少哪项权限，避免扩大授权 |
| `bash` | `command not found` | 核对程序是否存在以及名称和可用命令范围 |
| `bash` | `bash: timeout` 或 `context deadline exceeded` | 缩小操作范围，先验证最小步骤 |
| `bash` | `syntax error` | 核对引号、括号及参数格式 |

文件工具限 `read_file`、`write_file`、`edit_file`。通用失败、未知工具、取消、单独的 `bash: exit` 不追加。明确超时优先于命令输出中的其他特征，权限拒绝优先于其他文本推断。

## 诊断边界

- 分发前仅从确定的文件错误生成固定类别。路径或权限至少各有一条真实文件工具通路。不得把任意第三方错误文本直接送入会话。
- Bash 失败时沿用有界缓冲和 UTF-8 边界，保留非零退出或超时的有效诊断输出。通过受控错误携带诊断，分发结果包含失败类别、可安全展示的诊断原文和适用的截断标记。无输出也保留类别。无效输出不得把超时变为成功或隐藏原失败原因。
- 对发送给模型的诊断只保留已知安全的片段，例如 `command not found` 或 `syntax error`，剥离路径、参数和不可信前后缀。维持直接调用的失败返回值为空及通用错误脱敏。日志和飞书不增加原始输出。取消仍按原流程优先终止。
- 第 15 讲交接示例可用 `edit_file`、`{"path":"demo.txt","old_text":"# stale\nred","new_text":"blue"}` 和 `{"tool_call_id":"edit-1","output":"请重新读取文件","is_error":true}`。最终以测试捕获的首个失败三元组为准。

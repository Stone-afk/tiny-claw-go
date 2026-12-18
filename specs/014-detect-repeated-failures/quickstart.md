# 离线验收 · STON-84 v1

在与候选 Tree 一致的独立工作树根目录使用 Go 1.25 及支持竞态检测的环境。复用脚本化 Provider 和临时工作区，无需密钥或在线模型。

```sh
go test -race ./internal/engine -run 'TestReminder|TestRunTurnLimit' -v
go test ./...
```

| 用例 | 通过条件 |
| --- | --- |
| `TestReminder` | 在 `t.TempDir()` 里实际读取缺失的 `missing.txt`，三次不同编号、同参数。检查每次路径建议与第 3 次后的唯一提醒，脚本据此报告缺失文件。核对换键、成功重置和第四次不重复。 |
| `TestReminderAcrossBatch` | 覆盖 A/B/A/A、第二项先完成、成功位于触发点前后、同批多提醒。全体结果先于提醒，两个并发 Run 和同会话新 Run 的计数独立。 |
| `TestRunTurnLimit` | 上限 4 时忽略提醒，思考关闭和开启分别恰有 4 和 8 次模型请求，均为 4 次 Action。检验最后一轮终答、一次多工具、取消及工具上限。 |

核对三个测试确实执行并通过，保留请求计数、候选提交和 Tree SHA。再核对全包结果及[执行前后边界](contracts/reminder.md)。

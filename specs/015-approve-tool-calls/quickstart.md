# 离线验证 · STON-85 v1

使用已备好模块缓存、支持竞态检测的 Go 1.25 环境，在模块根目录运行。使用脚本模型、内存 Sender 与本地回调记录器。所有写入样例都在 `t.TempDir()` 内，无需账号、真实 webhook 或网络。

```sh
export GOPROXY=off GOTOOLCHAIN=local
go test -count=1 -v -run '^(TestMiddlewareOrder|TestApprovalLifecycle|TestApprovalRouting)$' ./internal/tools ./internal/feishu
go test -race ./internal/tools ./internal/feishu
go test ./...
```

确认三个命名测试实际运行。用通道或虚拟时钟同步，在测试退出前取消任务、等待 Bot 结束并关闭工作区资源。每项等待都设置上限。

| 用例 | 可核对的观察 |
| --- | --- |
| TestMiddlewareOrder | 记录查找后检查顺序、首拒短路、全放行、无检查、未知工具、参数副本隔离、原 ID 与理由 |
| TestApprovalLifecycle | 收到通知时断言目标不存在且工具计数为零。批准一次核对颜色表字节，拒绝或失败核对计数为零、原文件不变、待办清空。覆盖同步回复、发送失败、到期、取消、重放、同时批准与拒绝、参数变化、普通文件及路径别名 |
| TestApprovalRouting | 两个聊天使用不同目录和相同调用 ID，通知齐备后交错处理。错误聊天、错误用户、无效来源与格式错误不消耗申请。核对任务次数、下一轮历史、普通消息顺序、只读示例及结束时待办数 |

以 [接口契约](contracts/approval.md) 为预期，保存候选提交、Tree SHA、三项用例与两条回归命令的结果。这里的命令是验收步骤。

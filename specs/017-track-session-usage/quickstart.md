# 离线验收

在候选提交的独立工作树模块根运行。使用 Go 1.25、支持竞态检测的工具链和已缓存依赖。测试通过脚本化 Provider 或回环测试服务提供数据。

```sh
go test -race ./internal/observability ./internal/context ./internal/provider
go build ./cmd/claw
go test -race -count=1 ./internal/schema ./internal/engine ./cmd/claw
go test -race -count=1 -v -run '^TestCostTrackerTimeQuery$' ./internal/observability
```

确认最后一条确实执行了目标测试。`go build` 生成的 `claw` 不纳入提交。

| 顺序 | 请求结果 | 输入 | 输出 | 教学估算 CNY |
|---|---|---:|---:|---:|
| 1 | 请求时间工具 | 100 | 20 | 0.0000180 |
| 2 | 按原调用 ID 收到回执后回答 | 180 | 10 | 0.0000285 |

预期输入 280、输出 30、估算 0.0000465 元。交付按运行证据填入两次实际耗时。工具暂停时只应有第一笔计时结束，释放后才有第二次请求。

另核对两个适配器的有无用量及单边计数、错误伴消息、缺报价、无会话、并发会话快照、规划和真实子循环。检查标准输出未混入计量行，原始敏感文本不出现在新增日志里。

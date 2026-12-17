# STON-76 离线验证

在实现候选的独立工作树根目录使用 Go 1.25，预先准备模块缓存和支持竞争检测的编译环境。不要加载真实模型配置或飞书凭据。

```sh
export GOPROXY=off GOTOOLCHAIN=local
git rev-parse HEAD 'HEAD^{tree}'
git status --short
go test -race -count=1 -run '^(TestSessionIsolation|TestWorkingMemoryBoundary|TestSessionRunOrdering)$' -v ./internal/context ./internal/engine ./internal/feishu
go test -race ./...
go build ./...
```

逐项确认三个用例实际运行且通过。断言以脚本化 Provider 捕获的消息副本为准。

1. 两个临时目录放置不同规则和同名文件。核对两轮全部请求、调用 ID 和真实文件结果，B 请求的任何位置都没有“海盐”，A 也没有“梅子”。
2. 用固定历史比较每条消息。检查恰好六条、十二取六、从并发结果中间截断、全孤立、未截断和修改副本。原历史完整。
3. 在 A 第一轮设置同步屏障，确认 B 能独立完成且 A 第二问没有提前入账。放行后检查完整顺序，另测等待取消、失败恢复和飞书回报对象。

记录源码提交与 Tree、三项测试结果、全量竞争检查和构建退出码。检查当前目录没有改变被测源码。环境缺失或跳过用例需明确列出。

# STON-76 设计依据

基于 `f1338f7` 的接口和调用点。三项选择都可以用离线测试区分。

| 位置 | 选择与理由 | 反例 |
| --- | --- | --- |
| `internal/feishu/bot.go` | 通过事件校验后先按群排队，再异步处理。队列按进入顺序取任务。 | 每条消息先启动 goroutine 再抢锁，第二条可能抢先。只在 Run 内加锁会让下一条输入提前写入。 |
| `internal/engine/loop.go`、`cmd/claw/main.go` | 一次 Run 只截一次旧历史，保留本轮完整的工具交互。离线演示会按本轮位置回查调用。 | 每次 Generate 都重新裁六条，可能截掉当前轮仍需使用的调用和演示依据。 |
| `internal/tools/registry.go`、`internal/feishu/sample.go` | 调用方负责工具生命周期。按会话目录提供已注册的工具集，临时样例同时传出目录。 | 只换 System，沿用前一目录打开的 reader，读取同名文件时仍会串目录。并发覆盖共享 Registry 还会产生竞争。 |

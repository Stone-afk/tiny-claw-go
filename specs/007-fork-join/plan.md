# STON-46 · Fork-Join 实施方案

08-v1 · [需求与验收](spec.md) · [交付任务](tasks.md)

## 基线与影响

Go 1.25。任务基线 e1c9930 缺少前置实现。先从 origin/main 的 9d8c1fd 引入已合入的工具、入口、测试和对应规格。保持 Provider.Generate、Run(ctx, prompt)、Registry 与工具接口不变。

| 位置 | 实施方式 |
|---|---|
| internal/engine/loop.go | 主协程判定整批策略，按剩余预算预分配结果。合法批次每个请求独占一格。串行与并发复用执行和日志逻辑。 |
| internal/tools/registry.go | 说明 Run 前完成注册。共享映射只读，读取器关闭晚于整批汇合。 |
| cmd/claw/main.go | 在独立临时目录创建三个 0600 样本。离线模型只发一次三读请求，按本轮 Action 后的观察核对 ID，再汇总输出。 |
| internal/engine/loop_test.go、cmd/claw/main_test.go | 使用通道和 testing/synctest 控制重叠和放行时序。CLI 覆盖探针区分创建一次与读取三次。 |

## 汇合与异常

主协程逐项检查取消、调用合法性和预算。在启动前执行 WaitGroup.Add(1)，显式传索引与调用，协程 defer Done。主协程 Wait 后才读取结果并追加历史。工具返回 IsError 仍是完整观察。调度错误只保留已执行的副作用，等待已启动任务结束后返回，不重试或回滚。

## 验证与回退

按任务表验证，禁止以耗时推断并发。回退时同时恢复调度与默认离线示例及其测试，保留前置工具实现。

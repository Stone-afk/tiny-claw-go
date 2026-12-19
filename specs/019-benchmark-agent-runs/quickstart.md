# 离线验收与线上配置 · STON-89 v1

在模块根使用 Go 1.25、已备好的模块依赖和可写临时目录。以下均为待验证预期。

```sh
go test -race ./internal/eval ./internal/engine
go build ./cmd/bench
go run ./cmd/bench -offline
go test -count=1 -v -run '^TestBenchmarkSuite$' ./internal/eval
go test ./cmd/bench ./cmd/claw
```

1. 离线命令应显示 2 题、2 通过、100%，状态 0。核对真实生成的两个工作区、版本、测试和对应追踪。
2. 专项测试应验证正常 2/2 与空交卷 1/2。后一组的配置题在判卷失败，乘法题通过。核对失败前已计费用，按每百万输入、输出各 0.15 CNY 复算。故意失败应被测试准确断言，测试本身通过。
3. 记录一条真实失败断言及该次 `<WorkDir>/.claw/traces/trace_<session_tag>_<时间戳>.json` 的相对位置，保存脱敏追踪供交接。观察引擎正常结束但没有文件编辑的证据。命令测试使用相同失败场景断言非零退出。
4. 线上入口按 [命令契约](contracts/bench.md) 设置所选模型、协议、匹配的服务地址和环境密钥，执行 `go run ./cmd/bench` 将产生真实请求及可能的费用。本次验收只运行离线回归。真实能力需固定模型版本、题目和重复次数后另行采样，保留每次成败、费用和耗时。

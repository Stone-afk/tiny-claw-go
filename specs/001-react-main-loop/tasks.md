# 执行清单：从消息格式到离线 CLI

PLAN-v1 待审核 · 2026-12-13 · [实施方案](plan.md) · [已批准的规格 SPEC-v1](spec.md)

从仓库根目录执行。按 T001 到 T012 完成；T004 与 T005 可以交换顺序。方框表示**实施进度**，写完本文时均未勾选。测试任务的第一份证据是旧代码为什么不符合预期，第二份证据是实现后同一项检查通过。已有行为若本来就通过，作为回归样例保留。

## P1 · 一条消息能带两个调用

对应 FR-001、SC-001。只动消息类型与其测试。完成标志是工具收到的嵌套参数依然是对象和数组。

- [X] T001 [US1] 在 `internal/schema/message_test.go` 写一个带 A、B 的消息样例。编码为 JSON 后查实际键名，再解码比较正文、ID 和调用顺序；B 的参数里放一个含数组的对象。同时检查空的可选消息字段会省略，结果与工具描述使用讲义中的字段名。先运行 `go test ./internal/schema` 记录缺口。
- [X] T002 [US1] 将 `internal/schema/schema.go` 迁到 `internal/schema/message.go`，按规格定义三种角色、消息、调用、结果和工具描述。用 `json.RawMessage` 保存参数。再跑 T001，全部断言通过后进入 P2。

## P2 · 模型与工具各有一个入口

对应 FR-002、SC-002。依赖 T002。两个包的测试可分别运行。

- [X] T003 [US2] 在 `internal/provider/interface_test.go` 和 `internal/tools/registry_test.go` 写最小测试替身，用两条接口约定来调用它们。核对模型收到预设历史和工具清单；注册表返回工具描述，成功与失败样例均带正确 ID、输出和失败标志。记录当前接口不匹配的错误。
- [X] T004 [US2] 将 `internal/provider/provider.go` 的模型契约迁到 `internal/provider/interface.go`，定义 `LLMProvider.Generate`，返回一条消息指针或错误。运行 `go test ./internal/provider` 验证 T003 中的调用方。
- [X] T005 [US2] 将 `internal/tools/tools.go` 的分发契约迁到 `internal/tools/registry.go`，以 `Registry` 接口接收 `GetAvailableTools` 和 `Execute` 调用。删除旧 map 类型占用的同名声明。运行 `go test ./internal/tools`；可运行的 echo 实现在 T011 接入。

## P3 · 让模型先看到两次结果，再回答

对应 FR-003、FR-004、SC-003。依赖 T004 和 T005。此阶段用能记录输入的替身验证引擎，不依赖 CLI。

- [X] T006 [US3] 在 `internal/engine/engine_test.go` 迁移原有回填测试，编排两轮模型响应。第一次返回含公开正文的 A、B；A 返回错误原文，B 返回成功原文。第二次检查历史恰有五条，逐条核对角色、正文、完整调用列表和两个 ID；让第二轮工具清单与第一轮不同。检查 A、B 各执行一次，两个非空正文各显示一次。记录旧循环的失败结果。
- [X] T007 [US3] 在同一文件 `internal/engine/engine_test.go` 补停止路径：直接终答时零派发；模型报错时返回可追溯的原因；首次调用后取消时第二个工具不执行；同一引擎再次 Run 时历史重新开始。迁移原八次上限测试的替身，保留执行次数与返回错误两项断言。
- [X] T008 [US3] 将 `internal/engine/engine.go` 迁到 `internal/engine/loop.go`，实现构造函数与 `Run`。初始化 system、user 消息，每轮刷新工具清单，保存完整模型回复，显示公开正文。处理错误回复和直接终答。用 T007 的直接终答、模型错误和会话隔离样例核对。
- [X] T009 [US3] 在 `internal/engine/loop.go` 顺序派发调用并回填观察。每次派发前检查取消状态及现有调用上限。每次得到结果就按原调用 ID、原样输出追加一条 user 消息，工具失败也继续本轮。记录工作目录、轮次、执行情况及正常结束。运行 `go test -count=1 ./internal/engine`，T006、T007 均须通过。

## P4 · 从终端跑一次完整演示

对应 FR-005、SC-004。依赖 T009。这个阶段把模型替身、工具替身和引擎接到真实入口。

- [X] T010 [US4] 在 `cmd/claw/main_test.go` 固定 CLI 的三种输入：无参数、多个参数、显式空字符串。分别核对终答使用默认问候、空格拼接的文本、空文本；核对可见终答只输出一次。通过工具执行记录核实答复经过 echo，避免把直接打印输入误判为通过。
- [X] T011 [US4] 在 `cmd/claw/main.go` 接入模拟模型和模拟注册表。模型第一次请求 echo，随后通过 `ToolCallID` 找到观察并据此回答。echo 注册表负责解析 JSON、返回与调用对应的结果。保留启动提示、输入与错误退出行为，用当前工作目录创建引擎并调用 Run。格式化变更的 Go 文件，运行 `go test ./cmd/claw`，并确认旧 `Respond`、单调用字段及旧入口调用方已迁移。
- [X] T012 [US4] 在含 `go.mod` 的仓库根目录，对同一份最终代码运行下面的验收命令。记录提交或未提交差异、退出码、终端输出和测试结果，交给用户验收。

```sh
go test -count=1 ./...
go build ./...
go run ./cmd/claw 你好 tiny-claw-go
go run ./cmd/claw
```

预期四条命令退出 0。第三条的终答包含“你好 tiny-claw-go”，第四条的终答包含“你好，tiny-claw-go”。确认实际终答和运行日志分别出现在标准输出和标准错误。

**任务预算。** T001–T002 为 8、12 份；T003–T005 为 6、6、8 份；T006–T009 为 12、8、8、12 份；T010–T012 为 5、9、6 份。每项沿用方案中的阶段比例。路径范围见各任务；若需要访问真实模型、执行命令型工具或重新定义跨额度行为，先单独确认。

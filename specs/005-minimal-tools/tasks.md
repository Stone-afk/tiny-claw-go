# Tasks · 第 06 步 · 06-v1

STON-8 · 由 [规格](spec.md) 与 [计划](plan.md) 约束。完整版本获批后执行。Go 岗负责 T001 至 T017 和九项路径的统一集成。`data-model.md` 指同版工单附件中的字段表，不新增工程文件。复验与架构确认独立进行。

## Phase 1 · 基线

- [ ] T001 核对 `go.mod` 和 `internal/tools/registry.go` 的只读基线、工作区及授权路径。逐字集成 `specs/005-minimal-tools/spec.md`、`specs/005-minimal-tools/plan.md`、`specs/005-minimal-tools/tasks.md`，不改冻结文本。对应 AC-08。

## Phase 2 · 两个工具共用的输入约束

- [ ] T002 在 `internal/tools/write_file_test.go` 先写 API-01 表驱动测试，覆盖原始键、代理项、空串与拒绝前后的输入快照。对应 AC-01、AC-02。
- [ ] T003 在 `internal/tools/write_file.go` 实现两种固定字段集合的包内无损解析，按 `data-model.md` 的 `Write.path`、`Write.content`、`Command.command` 检查键和值。对应 AC-01、AC-02、AC-03。

## Phase 3 · US1 独立写入（P1）

先交付可独立核验的写入能力。以独立读盘和原读工具双重核对，拒绝样例清理前对比状态。

- [ ] T004 [P] [US1] 在 `internal/tools/write_file_test.go` 验证登记、两表隔离、嵌套、改短、清空、真实读取、路径和链接矩阵及写入中断。对应 AC-01、AC-02、SC-01。
- [ ] T005 [US1] 在 `internal/tools/write_file.go` 实现 API-02 的开根、逐级预检、创建目录、完整覆盖和关闭，执行 `data-model.md` 的 `Write.path`、`Write.content`。对应 AC-01、AC-02、SC-01。
- [ ] T006 [US1] 在 `internal/tools/write_file_test.go` 验证 API-05 同表先失败再成功、取消与关闭后调用，记录真实 I/O 残留和权限拒绝。对应 AC-02、AC-06、SC-01。

## Phase 4 · US2 本机有限命令（P1）

在独立临时目录验真实目录和版本。用同步替身及受控子进程核实异常、期限和两路输出，无需开启 CLI 演示。

- [ ] T007 [P] [US2] 在 `internal/tools/bash_test.go` 先写 API-01、API-03 和 API-04 的定义、注入、拒绝、限时、双流与编码边界测试。对应 AC-03 至 AC-05、SC-02。
- [ ] T008 [US2] 在 `internal/tools/bash.go` 实现两个构造器、真实执行器与同步回收，按 `data-model.md` 的 `Command.command`、`Command.directory`、`Command.deadline` 约束启动。对应 AC-03、AC-04、SC-02。
- [ ] T009 [US2] 在 `internal/tools/bash.go` 实现共享有界接收器和固定分类错误，落实 `data-model.md` 的 `Preview.body`、`Preview.truncated`。对应 AC-04、AC-05、AC-06、SC-03。
- [ ] T010 [US2] 在 `internal/tools/bash_test.go` 复验真实命令、子环境、先输出再失败、取消、收尾、竞态和同表恢复，记录实际身份、调用次数和缓冲占用。对应 AC-03 至 AC-06、SC-02、SC-03。

## Phase 5 · US3 完整演示和旧入口（P1）

两次重跑对照标记和版本，替换磁盘或历史中的值验证失败。单独运行旧入口与两种本地模拟会话，不需要真实密钥。

- [ ] T011 [P] [US3] 在 `cmd/claw/main_test.go` 写 API-06、API-07 的四轮旅程、坏批、篡改与删除前读盘测试，覆盖成功、提前失败和清理故障。对应 AC-07、SC-01。
- [ ] T012 [US3] 在 `cmd/claw/main_test.go` 加入开关、空串、多参数、错误配置和两种模拟协议主动点名再问天气的测试，统计本地构造与执行。对应 AC-08、SC-03。
- [ ] T013 [US3] 在 `cmd/claw/main.go` 按 API-06 选择入口、以固定代称代替目录日志、隔离初始化与注入本机受限函数，按 `data-model.md` 的 `Run.workspace`、`Run.marker` 创建本次资源。对应 AC-03、AC-07、AC-08、SC-02。
- [ ] T014 [US3] 在 `cmd/claw/main.go` 实现单项放行、真实结果捕获、单行版本筛选和诊断分层，落实 `data-model.md` 的 `Turn.request`、`Turn.result`。对应 AC-06、AC-07、SC-03。
- [ ] T015 [US3] 在 `cmd/claw/main.go` 实现新行动与观察的逐字比对、失败停发和总结暂存，按 `data-model.md` 的 `Run.step`、`Turn.observation`、`Run.answer` 推进。对应 AC-07。
- [ ] T016 [US3] 在 `cmd/claw/main.go` 实现幂等清理、复查取消与单次输出，覆盖部分初始化、关闭、删除和最终写出失败，遵守 `data-model.md` 的 `Run.workspace`、`Run.answer`。对应 AC-07、SC-01。

## Phase 6 · 集成与独立复验

- [ ] T017 核对 `internal/tools/write_file_test.go`、`internal/tools/bash_test.go`、`cmd/claw/main_test.go` 及全量回归。记录下列命令、退出码、读回值、版本、失败样例、真实与替身注入点、候选树和范围。对应全部十一项。
- [ ] T018 两位 QA 按 `specs/005-minimal-tools/spec.md` 和同版工单矩阵，各自验证全部 AC-01 至 AC-08 及 SC-01 至 SC-03，再双向交叉复验。架构师核对契约、范围、证据与回退，最终由负责人验收。

## Dependencies & Execution Order · 顺序与并行

T001 → T002 → T003。之后 T004 → T005 → T006 和 T007 → T008 → T009 → T010 可独立推进。T011 → T012 可与上述两条路径并行准备，前提是只用已约定接口设计测试。三个分支完成再执行 T013 → T014 → T015 → T016 → T017 → T018。标有 [P] 的三组分别使用不同测试文件，同文件保持串行。先证明 US1，再接 US2，最后由 US3 证明因果关系。任一阶段失败先修复，不减少验收范围。

## Implementation Strategy · 交接命令

仅在隔离环境、依赖已缓存且未继承真实凭证时执行。先清空两个入口变量，默认和主动演示分别核实。

```sh
unset LLM_PROTOCOL CLAW_LOCAL_DEMO
go test ./internal/tools -v
go test ./...
go test -race ./internal/tools ./cmd/claw
go run ./cmd/claw
LLM_PROTOCOL= CLAW_LOCAL_DEMO=1 go run ./cmd/claw
```

三份规格为冻结输入，实际进度与证据单独记入工单。没有整版开发授权不得执行以上任务。

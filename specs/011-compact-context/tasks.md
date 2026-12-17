# STON-79 阶梯式上下文压缩任务

v1 · 2026-12-18 · [需求](spec.md) · [方案](plan.md) · [验证](quickstart.md)

## 1 准备

- [ ] T001 在独立工作树核对规格提交、`go.mod` 和 `internal/context/session.go`，确认包含 `ad778f9` 的会话、窗口及成组追加逻辑。

## 2 测试基础

- [ ] T002 核对 `internal/engine/engine_test.go` 的 providerFunc 和 `internal/engine/session_test.go` 的请求快照方式。后续测试复用现有替身，逐次记录消息、工具定义和次数，期望值独立计算。

## 3 US1 大结果保留排障线索（P1）

单独运行 TestCompactor，验证 FR-02 至 FR-05。先使缺少相应行为的测试失败，再完成实现。

- [ ] T003 [P] [US1] 在 `internal/context/compactor_test.go` 编写 TestCompactor 表测，覆盖空与短历史、2999/3000、多调用名和原始参数计入、200/201、1000/1001、边界两侧、普通用户与 System、旧助手、4000 字节 ASCII、两处汉字、调用配对及原件不变。
- [ ] T004 [US1] 在 `internal/context/compactor.go` 实现 NewCompactor、共用字节估算和 Compact 的只读快路径及副本路径。按 data-model.md 的 `Compactor.MaxChars`、`Compactor.RetainLastMsgs`、`Message.ToolCalls`、`ToolCall.ID`、`ToolCall.Name`、`ToolCall.Arguments` 处理配置与调用。
- [ ] T005 [US1] 在 `internal/context/compactor.go` 按 data-model.md 的 `Message.Role`、`Message.ToolCallID`、`Message.Content` 实现分区折叠、UTF-8 内收和实际省略量标记，核对 T003 全部断言。

## 4 US2 每个阶段取最新窗口（P1）

以假 Provider 比对每次请求和完整会话，验证 FR-01、FR-05。

- [ ] T006 [P] [US2] 在 `internal/engine/session_test.go` 更新 TestRunWindow，构造超过 20 条的历史，逐次验证窗口移动、开头孤立结果处理、只前置一次 System 及历史未丢失。
- [ ] T007 [P] [US2] 在 `internal/engine/request_budget_test.go` 编写 TestRequestBudget 的成功路径，覆盖开关 Thinking、加入思考后保护区移动、工具返回后再请求、多 ID 及 4000 字节原件。近期裁剪用例预留标记空间。
- [ ] T008 [US2] 在 `internal/engine/loop.go` 按 data-model.md 的 `Request.Messages` 统一准备每次 Generate 的请求。保留运行级提示快照、思考与工具组原文、定义传递、取消和资源关闭。核对 T006、T007。

## 5 US3 超限阶段本地停止（P1）

以失败阶段收到的请求数和错误内容验证 FR-06。

- [ ] T009 [P] [US3] 在 `internal/engine/request_budget_test.go` 扩充 TestRequestBudget，覆盖可调上限、超大 System、用户、参数、标记计量、预算等值放行、首步拒发与仅 Action 超限。断言阶段、类型、精简后估算、上限、调用次数和原文留存。
- [ ] T010 [US3] 在 `internal/engine/loop.go` 按 data-model.md 的 `Request.EstimatedBytes` 及 `contracts/request.md` 对两入口应用相同默认配置，在共享准备路径重算，拒发超限请求并返回不含正文的错误。核对 T009。

## 6 验证与交接

- [ ] T011 [P] 按 `specs/011-compact-context/quickstart.md` 核实 FR-07，回报窗口外内容、折叠正文和结果中段可能缺失，以及独立持久保存目标和待办的要求。
- [ ] T012 在候选工作树按 `specs/011-compact-context/quickstart.md` 依次运行指定两包筛选测试和全量测试，报告结果、实际候选提交与 Tree。两位 QA 各自在独立工作树核对同版，分别验证流程回归与边界异常，再交换反例复验，换版重测。

## 依赖与分步验证

T001 → T002 → US1 → US2 → US3 → T012。先以 US1 验证压缩规则，再验证请求集成和超限处理。三个场景均为本次交付范围。T003 可与 T006 并行准备，T006 与 T007 分文件。T009 在 T007 后可与 T011 并行。共享文件按编号顺序修改。

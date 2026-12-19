# Tasks · 只读子助手

STON-86 · 第 17 讲 · v1 · 2026-12-19 · [需求](spec.md) · [方案](plan.md) · [接口](contracts/subagent.md)

## Phase 1 · 起点

- [ ] T001 在独立 Git worktree 检查规格提交、`go.mod` 和 `internal/tools/registry.go`，确认含第 16 讲的 Use。核实相对规格提交没有 IDE、配置、凭据或其他任务的差异。

## Phase 2 · 公共契约

- [ ] T002 在 `internal/tools/subagent_test.go` 用记录型 runner 确认必填参数、空白和无效输入零调用、成功摘要、错误链及主表原 ID 和错误状态。
- [ ] T003 在 `internal/tools/subagent.go` 按契约定义只含 RunSub 的 AgentRunner、可选进度接口和工具构造函数，实现校验和转交。保持 tools 不依赖 engine。按 [data-model.md](data-model.md) 核对 `ToolCall.ID`、`ToolCall.Arguments`、`Delegation.task_prompt`、`ToolResult.ToolCallID`、`ToolResult.Output` 与 `ToolResult.IsError`。

## Phase 3 · US1 根据证据写报告（P1）

独立验收 FR-001、FR-002、FR-004、FR-006。主线凭子摘要写一次报告，两个专用标记各自留在所属历史。

- [ ] T004 [P] [US1] 在 `internal/engine/subagent_test.go` 写 TestSubagentDelegation。用 t.TempDir() 和脚本 Provider 从真实索引回执取路径，从文件回执提取发布号，从委派摘要写报告。逐轮保存请求快照，确认子模型读到填充标记而后续主请求和主 Session 均无此标记。直接断言子表拒绝 write_file，核对主子定义、编号和 report.md 的唯一写入方。
- [ ] T005 [P] [US1] 在 `internal/engine/subagent_batch_test.go` 用通道让两个 read_file 同时进入并倒序完成，验证等待与顺序。覆盖无进度接收器和带进度接收器两条路径。
- [ ] T006 [US1] 在 `internal/engine/loop.go` 实现 RunSub，复用 Provider、压缩、预算检查和批处理，直接进入 Action，返回无工具调用的文本。按 [data-model.md](data-model.md) 管理 `RunSub.history`、`Message.ToolCallID` 和 `Message.Content`。隔离进度和主历史。

## Phase 4 · US2 限定权限（P1）

独立验收 FR-003、FR-006。对已装配的子表直接发起禁止调用并核对零副作用。

- [ ] T007 [P] [US2] 在 `cmd/claw/subagent_test.go` 以脚本模型检查真实装配，验证子表仅有 read_file，拒绝写、编辑、命令、递归委派、绝对路径、上级路径和越界链接。对比原文件字节，并验证普通入口不新增权限。
- [ ] T008 [P] [US2] 在 `internal/tools/subagent_test.go` 用计数器验证主表拒绝时 runner 未启动、子表拒绝时读取器未执行。检查错误归属和工作区外样例没有泄露。
- [ ] T009 [US2] 在 `cmd/claw/main.go` 按方案绑定可信目录与独立子读取器，配置只读检查，构造引擎后只向主表注册 spawn_subagent。覆盖成功、失败退出时的资源关闭，保留既有入口。

## Phase 5 · US3 停止和失败（P2）

独立验收 FR-001、FR-004、FR-005。实际计数，验证第十轮两种结局、错误恢复和取消收尾。

- [ ] T010 [P] [US3] 在 `internal/engine/subagent_limits_test.go` 覆盖第十轮文本、连续十轮有工具、推理失败、压缩前后预算、启动前取消和并行读取中取消。核对请求数、已启动读取全部结束以及主循环额度保持原样。
- [ ] T011 [P] [US3] 在 `internal/engine/subagent_test.go` 检查文件缺失后的子错误回执、按提示恢复、委派失败脱敏与再次委派不串历史。
- [ ] T012 [US3] 在 `internal/engine/loop.go` 完成 [data-model.md](data-model.md) 的 `RunSub.round` 边界、取消传播、模型响应校验和子读取恢复提示，验证超限保留错误且没有第十一次 Generate。

## Phase 6 · 验证与交接

- [ ] T013 从模块根按 [quickstart.md](quickstart.md) 运行 `go test -race ./internal/engine ./internal/tools`、命令行回归和 `go build ./cmd/claw`。记录实际结果，排除构建产物。
- [ ] T014 在 STON-86 交回分支、候选提交、Tree SHA、文件清单、主子消息各一份摘要与 `internal/provider/interface.go` 的实际注入位置。双 QA 和双安全各用独立工作树核对同一 Tree，分别独立验证后交换反例复验。

## Dependencies & Execution Order

T001 → T002 → T003 → US1 → US2 与 US3 → T013 → T014。各阶段先检验反例，再完成对应实现。US1 的 T004 与 T005、US2 的 T007 与 T008、US3 的 T010 与 T011 可分别并行。跨阶段修改同一文件时串行。

## Implementation Strategy

先在临时工作区打通 US1 的最小取证路径。接入入口前验证 US2 的权限边界，补齐 US3 后整体验收。测试依据调用记录和文件内容，终端文字仅供排查。

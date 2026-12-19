# Tasks · 工具执行前的人工审批

STON-85 · 第 16 讲 · v1 · 2026-12-18 · [需求](spec.md) · [方案](plan.md) · [契约](contracts/approval.md)

## Phase 1 · 准备

- [ ] T001 在独立 Git worktree 核对交接提交、`go.mod` 与 [quickstart.md](quickstart.md) 的离线条件，确认包含第 15 讲基线且没有其他任务的改动。

## Phase 2 · 共有约束

- [ ] T002 对照 `internal/schema/message.go`、`internal/engine/loop.go`、`internal/feishu/sample.go`，确认参数所有权、任务上下文与只读装配。以 `internal/feishu/sample_test.go` 的 TestSampleReadOnly 为回归基准。

## Phase 3 · US1 先检查再执行（P1）

FR-001。以 TestMiddlewareOrder 记录检查顺序和实际执行次数，独立验证 SC-001。

- [ ] T003 [P] [US1] 在 `internal/tools/registry_test.go` 增加 TestMiddlewareOrder，覆盖未知工具、无中间件、顺序放行、首拒短路、参数副本隔离、原 ID 与理由，更新 stubRegistry。
- [ ] T004 [P] [US1] 在 `internal/engine/engine_test.go` 为 registryStub 同步 Use 接口，保留原有调用及回执断言。
- [ ] T005 [US1] 在 `internal/tools/registry.go` 实现 MiddlewareFunc、Registry.Use、实例级有序检查和执行前取消检查。按 [data-model.md](data-model.md) 的 `结果.允许标记`、`结果.可展示的理由` 生成失败回执，保留既有错误处理。

## Phase 4 · US2 一次性写入审批（P1）

FR-002 至 FR-004。TestApprovalLifecycle 直接驱动管理器与真实临时写工具，独立验证 SC-002 和普通样例边界。

- [ ] T006 [US2] 在 `internal/feishu/approval_test.go` 编写 TestApprovalLifecycle，用 `t.TempDir()`、虚构颜色表、计数包装器及可同步回复的内存 Sender 验证通知前登记、执行前文件缺失、批准一次、拒绝、取消、超时、发送失败和全部出口清理。增加回复竞争、重放、参数变化、正文匹配、路径别名及歧义字段反例。
- [ ] T007 [P] [US2] 在 `internal/tools/write_file.go` 复用严格字段解析，为受控策略提供与写工具一致的路径判断，保留已有根目录、链接及文件校验。
- [ ] T008 [P] [US2] 在 `internal/feishu/approval.go` 实现可注入的 ApprovalManager，按 [data-model.md](data-model.md) 的 `申请.唯一待办 ID`、`申请.任务绑定`、`申请.调用 ID`、`申请.工具名`、`申请.参数快照`、`申请.有效期限`、`申请.专属结果通道` 登记并有界等待，所有出口清理。
- [ ] T009 [US2] 在 `internal/feishu/approval.go` 实现 Resolve，依据 [data-model.md](data-model.md) 的 `回复.待办 ID`、`回复.已验证聊天与用户`、`回复.批准或拒绝` 核对身份及时效并一次取走申请，在锁外投递决定。
- [ ] T010 [US2] 在 `internal/feishu/approval.go` 接入写入规则与本次通知回执。按 `contracts/approval.md` 区分受控目标、普通样例及拒绝项，通知失败优先于已到达的批准。验证未批准时受控工具执行次数为零。

## Phase 5 · US3 聊天隔离与消息分流（P1）

FR-003 至 FR-006。TestApprovalRouting 使用内存回调验证 SC-003。两项申请中只有获批的一项执行写入。第 09 讲回归与第 17 讲交接共同覆盖 SC-004。

- [ ] T011 [P] [US3] 在 `internal/feishu/approval_routing_test.go` 编写 TestApprovalRouting，脚本模型让两段聊天复用调用 ID，分别装配专用 Registry 和临时工作区。同步等两次通知，再交错批准与拒绝，核对通知目标、调用计数、文件字节和待办清空。
- [ ] T012 [P] [US3] 在 `internal/feishu/bot_test.go` 增加回调反例与同会话排队回归，覆盖错误来源、聊天、用户、格式、过期和重复回复。检查普通消息顺序、任务数及模型历史，保留旧回调只读测试。
- [ ] T013 [US3] 在 `internal/feishu/bot.go` 增加可选注入和返回发送错误的通知路径，入队前绑定 [data-model.md](data-model.md) 的 `任务绑定.runID`、`任务绑定.chatID`、`任务绑定.允许的审批人 ID`、`任务绑定.当次 Reporter`。
- [ ] T014 [US3] 在 `internal/feishu/bot.go` 校验来源后、获取会话前分流审批控制消息。有效回复直接调 Resolve，无效回复结束处理。普通消息沿用 Enqueue，保留原有事件校验与任务生命周期。

## Phase 6 · 验收与交接

- [ ] T015 按 [quickstart.md](quickstart.md) 确认三个命名测试实际执行，运行 `go test -race ./internal/tools ./internal/feishu` 和 `go test ./...`，记录结果与失败详情。
- [ ] T016 按 [contracts/approval.md](contracts/approval.md) 核对第 17 讲子 Registry、工作区和中间件来源。回报候选提交和 Tree SHA、变更清单、离线测试及零执行证据，供同版 QA 和安全复验。

## Dependencies & Execution Order

准备 → 共有约束 → US1 → US2 → US3 → 验收与交接。每个故事先写用例确认缺口，再实现并复跑。US1 是首个可独立验证的增量。完整交付涵盖全部三个故事。

可并行的任务包括 US1 的 T003 与 T004、US2 在 T006 后的 T007 与 T008，以及 US3 的 T011 与 T012。涉及同一文件的后续修改按编号顺序完成。

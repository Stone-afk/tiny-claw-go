# Tasks · 飞书 AgentOps

STON-91 · v1 · 小需求试点 P1 · [需求](spec.md) · [方案](plan.md) · [接口](contracts/agentops.md)

## Phase 1 · 准备

- [ ] T001 在独立 Git worktree 核对规格提交及其父提交 `05ee99809b9ae29f936e856433f067740e49aeca`，确认 `go.mod`、`cmd/claw/main.go` 和 `cmd/bench/main.go` 版本，避免引入其他分支历史。

## Phase 2 · 共用基础

- [ ] T002 在 `internal/feishu/bot_test.go` 增加工厂与现有构造器兼容测试，锁住回调返回、标准 JSON 文本解析、原事件校验与审批分流。
- [ ] T003 在 `internal/feishu/bot.go` 复用可注入 Sender，增加按 Session 装配 Engine 的入口，保留既有 SDK 处理链。按 [data-model.md](data-model.md) 的 `Session.ID`、`Session.WorkDir`、`Run.binding` 绑定 Reporter 及 Context。

## Phase 3 · US1 群内修复与拒绝重载（P1）

**独立验收** 运行 TestAgentOpsApprovalFlow，核对两项决定及实际效果，覆盖 FR-003 至 FR-006、SC-001。

- [ ] T004 [P] [US1] 在 `cmd/agentops/flow_test.go` 用 t.TempDir() 准备 AGENTS.md、.claw/skills/ops_troubleshoot/SKILL.md、error.log、nginx.conf。编写 TestAgentOpsApprovalFlow，通过 httptest、假身份与假模型验证“分析样例 502”按日志、配置、编辑、模拟重载、总结的顺序推进。
- [ ] T005 [P] [US1] 在 `internal/feishu/approval_test.go` 用调用计数验证编辑拒绝、批准一次、重载单独求批、批准模拟重载可计数、通知失败与原编号错误回执。
- [ ] T006 [US1] 在 `internal/feishu/approval.go` 提取共用等待逻辑，保留原颜色策略，按 [data-model.md](data-model.md) 的 `Pending.key`、`Pending.request`、`Decision.source`、`Decision.value` 先登记再通知，锁外等待，所有出口清理。
- [ ] T007 [US1] 在 `cmd/agentops/registry.go` 按工作区装配 read_file、edit_file 与 simulate_reload 计数器，安装审批策略，校验目标及参数，关闭资源。不得开放真实命令或额外写工具。
- [ ] T008 [US1] 在 `cmd/agentops/main.go` 把注入的模型、会话 CostTracker、Registry、Trace 和同一审批管理器接入 Bot。让 T004 核对审批前文件未变、批准后唯一替换、拒绝后零重载、原群收到准确结论。

## Phase 4 · US2 会话隔离与异常（P1）

**独立验收** 使用两个群、相同调用编号和独立目录反序审批，验证无串用、无残留，覆盖 FR-002 至 FR-005、SC-002/003。

- [ ] T009 [P] [US2] 在 `internal/feishu/approval_routing_test.go` 覆盖串群、错人、无效口令、并发决定、旧编号重放、取消、超时、立即回复后通知失败。检查未授权执行数、残余待审均为零。
- [ ] T010 [P] [US2] 在 `cmd/agentops/session_test.go` 验证同群排队、审批优先和跨群并发。用不同用量核对历史、消息目的地、账本、Trace、文件及任务退出。
- [ ] T011 [US2] 在 `internal/feishu/bot.go` 完成服务上下文取消、同步入队和后台任务收尾，在 `internal/feishu/approval.go` 核对一次性决定及到期竞争。确认错误回复不消耗合法申请。

## Phase 5 · US3 真实装配与本机验收（P2）

**独立验收** 缺项明确失败，假的 SDK 传输与本机请求经过正式入口，三个命令均能构建，覆盖 FR-001/006/007、SC-004。

- [ ] T012 [P] [US3] 在 `cmd/agentops/main_test.go` 以假环境覆盖配置缺项、Provider 选项、未知群和不可用工作区，检查错误不泄露凭据。
- [ ] T013 [P] [US3] 在 `cmd/agentops/sender_test.go` 用假传输验证 SDK 原群文本发送、转义、网络及平台业务失败，验证回调与挑战处理走正式路由。
- [ ] T014 [US3] 在 `cmd/agentops/main.go` 按接口约定读取环境并校验，装配 provider.FromEnv、SDK dispatcher 与消息客户端，以 net/http 在 :48080 提供 /webhook/event。停止接收、取消、等待任务结束。
- [ ] T015 [US3] 在 `cmd/agentops/flow_test.go` 按 [data-model.md](data-model.md) 的 `Evidence.run` 核对本次消息、差异、计数、账单、Trace，按 [quickstart.md](quickstart.md) 整理三个入口用法。

## Phase 6 · 回归与送测

- [ ] T016 在模块根按 [quickstart.md](quickstart.md) 执行 `go test -race -count=1 ./internal/feishu ./cmd/agentops` 和 `go build ./cmd/...`。记录真实输出与缺口，仅本机测试和编译。
- [ ] T017 核对 `internal/feishu/`、`cmd/agentops/` 和完整变更范围，交接规格版本、候选提交、完整 Tree 与 T015/T016 证据。两位 QA 分别在独立工作树核对同版，先独测再互换反例并双向复验。

## 依赖与执行策略

T001 → T002 → T003 → US1 → US2 与 US3 → T016 → T017。先验证单群最小流程，完整验收须包括三个故事。每组测试先确认能揭示缺失行为，再实现并重跑。

- US1 可并行准备 T004 和 T005，再依次执行 T006 至 T008。
- US2 可并行准备 T009 和 T010，再执行 T011。
- US3 可并行准备 T012 和 T013，T014 后执行 T015。集成后重跑同一入口的端到端测试。

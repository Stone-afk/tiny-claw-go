# Implementation Plan · 群内排障与两次审批

STON-91 · v1 · 2026-12-19 · 小需求试点 P1 · `agent/lead/ston-91` · [需求](spec.md)

## Summary

以第 21 讲交付 `05ee99809b9ae29f936e856433f067740e49aeca` 为基线。新增独立服务入口，在现有 Bot 中接入会话工厂，把配置编辑与模拟重载交给同一审批管理器逐项裁决。用本机事件回放验证副作用、用量与追踪。

## Technical Context

- Go 1.25、已有飞书 SDK v3.5.3、标准库 net/http 与 encoding/json、现有 provider.FromEnv。保持一个 Go 模块及三个独立命令。
- 进程内 Session、队列和 pending。工作区文件与 Trace 落在各自目录。每群串行，不同群并行，回调不等待模型、消息发送或审批。
- 使用 t.TempDir、httptest、假发送传输、假模型和内存计数。全程不访问外部平台或真实运维环境。执行指定两包竞态测试并构建全部命令。

## Constitution Check

设计前核对 `.specify/memory/constitution.md`，内容为未填写模板。按工单限定真实装配和离线验收，保留既有认证、按目录限制工具与调用前拦截。设计后逐项核对，无新增特权工具和外部验收依赖。

## Project Structure

### Documentation

同目录包含 [取舍](research.md)、[状态与数据](data-model.md)、[接口](contracts/agentops.md)、[验收指南](quickstart.md)、[任务](tasks.md) 和 [规格检查](checklists/requirements.md)。

### Source Code

| 位置 | 责任 |
| --- | --- |
| `internal/feishu/bot.go` | 复用 Sender 注入点、事件验证与文本解析，扩展按 Session 创建 Engine 的工厂，维持原构造器及示例。 |
| `internal/feishu/approval.go` | 共用申请登记、身份校验、一次性答复与清理，拆开颜色示例策略和本章策略。 |
| `cmd/agentops/main.go` | 配置校验、真实 SDK 收发和模型、会话工厂、工具、服务生命周期。辅助装配可在同包分文件。 |
| `internal/feishu/*_test.go`、`cmd/agentops/*_test.go` | 分别覆盖审批状态与调度、入口装配与端到端证据。 |

## 运行设计

1. **入口与分流（FR-001/002）** 真实服务和 httptest 共用 Bot 的 SDK dispatcher、httpserverext.NewEventHandlerFunc 及原验证逻辑。校验事件、可信目录映射和嵌套 JSON 文本。优先消费审批口令，格式错误也不入模型。保留旧版挑战响应、加密、大小限制和日志脱敏。
2. **会话装配（FR-002/003）** SessionManager 按 chatID 取会话。工厂只做轻量绑定，用该 Session 创建 CostTracker 和 NewWorkspaceEngine。Reporter 既显式传给引擎，又放入以同一审批管理器为键的 Context。使用服务上下文派生任务时限，避免 HTTP 返回取消任务。同步调用 Engine.Enqueue 占位，后台只执行一次。停止接单后取消并 Wait，资源在任务结束时释放。
3. **效果边界（FR-003/004）** RegistryFactory 仅从 Session.WorkDir 打开受限 read_file、edit_file 和内存 simulate_reload。编辑限定样例 nginx.conf，策略校验与执行使用同一参数快照，拒绝歧义及越界。只读免批，编辑和模拟重载逐次求批。禁用计划写入，不注册 Bash 或通用写工具。提示和技能提供排障顺序，最终授权由 Registry.Use 执行。
4. **审批（FR-004/005）** 先登记后通知，等待期间释放锁。按群和调用编号区分申请，以一次性申请号防重放。拒绝、通知失败、取消、超时均不能执行。让 Registry 返回带原调用编号和原因的错误回执。详见状态约束。
5. **核验（FR-006/007）** 开启 RequireTrace，复用工作区可用性检查及 Session.UsageSnapshot。测试根据真实回执推进假模型，断言文件、执行计数、聊天结论、账单与追踪一致。原有 CLI、bench、只读示例及颜色审批策略保持兼容。

## 交付

开发自测后提供候选提交及完整 Tree。两位 QA 各在独立工作树核对同版，分别独测流程回归和边界异常，交换反例双向复验。仅放行证据齐全的版本。技术审核通过后再安排原开发推送，合并由创建人执行。

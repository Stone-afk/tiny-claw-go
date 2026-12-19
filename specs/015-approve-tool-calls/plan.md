# Implementation Plan · 工具执行前的人工审批

STON-85 · 第 16 讲 · v1 · 2026-12-18 · `agent/lead/ston-85` · [需求](spec.md)

基线 `3d55a717871f82363963d58b7ca6e956b51c1a1f`

## Summary

注册表统一控制实际执行。审批管理器把一项请求与一个等待者配对。飞书入口在校验后直接传递审批决定，普通消息继续进入会话队列。仅审批测试装配写能力。

## Technical Context

Go 1.25 单模块，沿用现有 SDK、标准库、脚本化 Provider 与内存 Sender。每次调用的检查开销随中间件数量线性增长，待办表只保留活动申请。审批只在当前进程有效。离线运行竞态检测和全量回归，见[验证指南](quickstart.md)。

## Constitution Check

设计前后均核对了项目宪章，当前只有模板。按本单和已有测试保留原调用编号、错误脱敏、并发只读、会话顺序、取消及工作区限制。既有回调校验和只读装配不放宽。

## Project Structure

设计依据见[取舍](research.md)，状态与并发约束见[数据模型](data-model.md)，交互边界见[接口与第 17 讲交接](contracts/approval.md)。

### 1. 执行顺序与参数所有权 · FR-001

在 `internal/tools/registry.go` 将底层映射封装进持有工具表和有序中间件切片的实例。扩展 `Registry.Use`，装配结束后只读。同步更新 `internal/tools/registry_test.go` 与 `internal/engine/engine_test.go` 的独立替身。未知工具维持原错误。已注册工具进入中间件链前固定参数，给每项检查独立的字节副本，执行使用固定的原始值。首项拒绝短路。通过后在调用工具前再检查取消信号。保留原有工具错误处理。

### 2. 一次性决定 · FR-002 至 FR-004

在 `internal/feishu/approval.go` 注入有正超时的 `ApprovalManager`。审批练习按[契约](contracts/approval.md)校验写入，复用 `internal/tools/write_file.go` 的严格参数解析。管理器登记、匹配和移除待办时使用短临界区。发送、等待和工具调用都在锁外。超时从通知前开始，Sender 必须响应取消。仅通知成功、收到匹配批准且仍在有效期内时返回允许。联系不到审批人直接返回安全失败理由。

### 3. 回调和运行隔离 · FR-003 至 FR-005

在 `internal/feishu/bot.go` 保持现有构造入口可用，额外提供显式注入方式。启用审批的 Bot 与注册表使用同一个管理器。在已有 SDK、事件令牌、结构、文本和可信工作区校验后，先解析审批命令，校验发送者并直接调用 Resolve，随后返回。此路径不取会话、不生成 Run 编号、不入队。

普通消息继续创建本次 `FeishuReporter`。在 `agent.Enqueue` 前将审批所需的只读信息随任务上下文传入，沿用原任务超时。审批通知用该 Reporter 提供的可返回错误的发送方法。保持普通进度发送失败处理不变。日志和拒绝理由不展示待办编号、原始参数、用户身份及底层错误。保留原有模型调用记录，审批控制消息不写入该记录。

### 4. 装配和证据 · FR-006

测试用 `engine.NewWorkspaceEngine` 的工厂按可信目录逐次创建独立 Registry，注册受控写工具和检查后再交给 Run，随 Run 关闭资源。不得在共享注册表运行中追加中间件。保留 `internal/feishu/sample.go` 的只读示例。按[任务清单](tasks.md)记录离线测试证据与候选版本。

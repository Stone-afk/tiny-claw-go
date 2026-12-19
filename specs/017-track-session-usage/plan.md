# 会话的模型用量与耗时 · 实施方案

STON-87 · v1 · 2026-12-19 · `agent/lead/ston-87` · [需求](spec.md)

## Summary

以 STON-86 的 `987beae7cbf3ddd4c63c761a202a42a206004906` 为基线。终端先取得会话，再将其绑定到一个 `CostTracker`。主循环、规划和子循环复用该实例，每次只计量一次下游 `Generate`。会话持有合计，逐笔明细随请求输出。

## Technical Context

Go 1.25.0 单模块 CLI，沿用 OpenAI Go v3.30.0 与 Anthropic Go v1.30.0。使用标准库时钟、已有 `sync.RWMutex`、本地测试服务和竞态检测。每次更新及读取均为常量时间，按会话保存固定大小的累计数据。调用期间不持有账本锁。不新增网络访问、文件存储或依赖。

## Constitution Check

项目章程仍是未填模板。设计前核对了工单与已有注入点，设计后复核接口兼容、会话隔离、离线测试与输出脱敏，未引入新的权限和执行路径。

## Project Structure

### Documentation

`specs/017-track-session-usage/` 包含 [依据](research.md)、[数据规则](data-model.md)、[接口契约](contracts/usage.md)、[验收方法](quickstart.md) 和 [任务](tasks.md)。

### Source Code

1. **协议适配（FR-001）** 在 `internal/schema/message.go` 加可空用量。`internal/provider/openai.go` 和 `internal/provider/anthropic.go` 各映射本次响应计数。保持既有历史转换、角色校验、文本和工具结构。缺失或无效读数不能导致原本成功的回答失败。
2. **单次计量（FR-002、FR-003）** 新建 `internal/observability/tracker.go`。在调用前取 `time.Now()`，返回后立即取 `time.Since(start)`，再分类、估价和输出。用 `deepseek-flash` 显式匹配教学价。按 `(float64(input) × inputRate + float64(output) × outputRate) / 1_000_000` 计算。未知价保留数量与缺报价状态。出错、空回复、无有效用量均跳过累计。全程不改写消息、错误或回执。
3. **会话合计（FR-004）** 在 `internal/context/session.go` 的 `session` 包复用 `Session.mu`。`RecordUsage` 一次写入一笔，`UsageSnapshot` 用读锁复制合计后释放锁。使用值传递，避免反向依赖观测包。禁止从历史回扫补账，禁止用全局指针切换会话。
4. **终端装配（FR-004、FR-005）** 调整 `cmd/claw/main.go` 和 `cmd/claw/reporter.go`，将 `runTerminal` 内创建会话的步骤前移。普通终端与计划入口给 `NewAgentEngine` 或 `withPlanEngine` 传入已包装的 Provider，`Handle` 使用同一会话。保留默认演示与专用演示行为。合计从快照打印到 stderr，回答仍走 stdout。错误退出也保留已发生的计量和原错误。
5. **验证与后续** 用真实引擎、脚本模型和可暂停的时间工具核对两笔读数。设同步点检查事件顺序，金额误差上限 `1e-12` 元。分别覆盖协议回归、失败、两会话并发读写、规划、`RunSub` 一次计量和子历史隔离。第 19 讲以 `internal/engine/loop.go` 的 `(*AgentEngine).Run` 作为完整任务起点，本次不实现追踪树。

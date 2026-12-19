# 追踪树实施方案

STON-88 · v1 · 2026-12-19 · `agent/lead/ston-88` · [需求](spec.md)

## Summary

以 STON-87 远端提交 `83802fc539e609b36b9afffe4cec49db34adff31` 为基线。运行持有自己的树，轮次把相同的父节点传给并行工具。复用现有等待点，一次结束、一份导出。

## Technical Context

Go 1.25 单模块 CLI 及飞书共用引擎，使用标准库与已有会话、注册表、压缩器和 CostTracker。树占用随实际节点数线性增长。锁只保护节点更新，不跨越模型调用、中间件、工具执行和磁盘操作。保持离线可测，不增加第三方依赖。

## Constitution Check

项目章程仍是未填模板。设计前对照工单与现有入口，设计后复核了并发归属、目录隔离、失败保真、离线验收及计费兼容性。工具权限和调用预算不变。

## Project Structure

### Documentation

`specs/018-trace-agent-runs/` 包含[依据](research.md)、[数据模型](data-model.md)、[文件契约](contracts/trace.md)、[复验与交接](quickstart.md)及[任务](tasks.md)。

### Source Code

1. **节点与归属（FR-001 至 FR-003）** 在 `internal/observability/trace.go` 定义 Span、StartSpan(ctx, name)、EndSpan、AddAttribute、ExportTraceToFile。私有 context 键指向当前节点。创建子节点时持父锁追加，返回携带子节点且保留上游取消信号的上下文。属性与结束操作受节点锁保护。无跟踪父节点的独立工具调用保持原有语义。
2. **运行与轮次（FR-001 至 FR-003、FR-005）** 在 `internal/engine/loop.go` 的 Run 入口创建 Agent.Run，覆盖提前返回。保留关闭注册表的原有错误处理。每轮从根派生 turnCtx，在单轮函数内结束 Turn-N。调用次数和 ReminderInjector 仍属整个 Run。沿用 executeBatch 的预检、按索引回填与等待，包含取消和局部启动后失败路径。首轮结束后再开始次轮。
3. **模型（FR-002、FR-004）** 在 generate 压缩后读取消息数，经过预算与取消检查才围绕现有 Generate 建 LLM.Thinking 或 LLM.Action。直接使用已装配的 Provider，保留原返回校验、包装错误和单次计费。工具从 turnCtx 派生，与模型节点同级。RunSub 复用现有调用链，不单独导出或覆盖主轮计数。
4. **工具（FR-004、FR-006）** 在 `internal/tools/registry.go` 的 Execute 入口从传入的 turnCtx 建 Tool.Execute，按[契约](contracts/trace.md)提取摘要。查找失败、拒绝、取消、执行出错与成功都结束节点。中间件快照、拒绝理由回传、工具调用次数、恢复与提醒顺序保持不变。
5. **导出（FR-005、FR-006）** 已启动工作全部返回后结束根并序列化一次。用 os.OpenRoot 限定 Session.WorkDir，空工作区禁止回退。相对根创建专用目录，避免链接逃逸，排他创建私有文件。检查编码、建目录、打开、写入和关闭错误，失败只清理本次新建的残件。导出错误由引擎输出脱敏诊断，保留原任务结果和错误链。
6. **验证（FR-007）** 把 `internal/observability/tracker_test.go` 中依赖引擎的测试放到外部测试包，避免测试循环引用。需要派生上下文的集成断言改查上游值、取消与截止时间，保留直接调用时的透传断言。按 [quickstart.md](quickstart.md) 做离线实测并提供真实脱敏树。

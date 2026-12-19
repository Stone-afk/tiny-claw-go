# 追踪树开发任务

STON-88 · v1 · [需求](spec.md) · [方案](plan.md) · [文件契约](contracts/trace.md)

## 1　准备

- [ ] T001 在独立工作树核对规格提交的父提交为 `83802fc`，确认 `internal/observability/tracker.go`、`internal/tools/registry.go` 和 `internal/engine/loop.go` 的计费、审批及并发入口齐全。
- [ ] T002 调整 `internal/observability/tracker_test.go` 的集成测试包边界，消除引擎与工具反向导入后的测试依赖环。保留所有计费、时序和直接透传检查。

## 2　共用节点与导出

- [ ] T003 在 `internal/observability/trace_test.go` 先测并发追加、并发属性写入、取消传播、结束幂等及子节点齐全。
- [ ] T004 在 `internal/observability/trace.go` 实现 StartSpan、EndSpan、AddAttribute 和私有上下文键，按 [data-model.md](data-model.md) 约束 Span.Name、Span.StartTime、Span.EndTime、Span.DurationMs、Span.Attributes、Span.Children。
- [ ] T005 在 `internal/observability/trace.go` 实现 ExportTraceToFile，按契约在工作区内排他写入已结束的树，检查并返回各阶段错误。

## 3　US1 并发复盘（P1）

独立验收以 SC-001 的七节点树为准，校验同轮重叠、轮次顺序、计数与回执。

- [ ] T006 [P] [US1] 在 `internal/engine/trace_test.go` 先写 TestTraceParallelTurns。用 t.TempDir()、脚本 Provider、真实 Registry 和不同路径及 ID 的两个 read_file。用有超时的 channel 屏障等待两者进入，逆序释放，第二轮只返回文字。解析唯一 JSON，按名称和调用 ID 检查父子、重叠、首轮结束不晚于次轮开始、全部节点已结束及回执原序。
- [ ] T007 [P] [US1] 在 `internal/engine/loop_test.go` 与 `internal/observability/tracker_test.go` 检验派生上下文的值、取消及适用的截止时间。保留并发和单次记账断言。
- [ ] T008 [US1] 在 `internal/engine/loop.go` 接入 Agent.Run、逐轮 Turn-N 和结束后单次导出。用 turnCtx 进入 executeBatch，等已启动调用全部返回。保留跨轮预算与提醒器。
- [ ] T009 [US1] 在 `internal/engine/loop.go` 的 generate 接入 LLM.Thinking 与 LLM.Action，记录压缩后消息数。在 `internal/engine/trace_test.go` 对照实际请求验证思考开关、压缩及无额外计费。
- [ ] T010 [US1] 在 `internal/tools/registry.go` 的 Execute 中从轮次上下文创建同级 Tool.Execute，记录工具名、调用 ID、筛选摘要和终态，不改变原有分发与结果。

## 4　US2 失败复盘（P1）

独立验收对照 SC-002，确认拒绝零执行、工具错误可辨、模型失败与取消保留原错误。

- [ ] T011 [P] [US2] 在 `internal/tools/registry_test.go` 验证未知工具、中间件拒绝、空拒绝原因、工具失败和成功，核对调用次数、原始回执和分类。
- [ ] T012 [P] [US2] 在 `internal/engine/trace_test.go` 验证中间件拒绝、模型报错、并发中途取消时仍有完整文件，检查原错误链、恢复提示与无虚构调用。
- [ ] T013 [US2] 在 `internal/tools/registry.go` 完成拦截标识与错误、取消分支收尾。在 `internal/engine/loop.go` 覆盖提前返回、预算失败、模型失败和取消路径，保持原有错误与已启动工作的等待点。

## 5　US3 工作区隔离（P2）

独立验收按 SC-003 核对文件数量、落点、内容与导出错误。

- [ ] T014 [P] [US3] 在 `internal/observability/trace_test.go` 验证特殊会话名、同名冲突、目录被文件占用、符号链接越界和重复并发导出，确认无覆盖或残件。
- [ ] T015 [P] [US3] 在 `internal/engine/trace_test.go` 验证不同会话不串树、敏感标记未落盘、空目录不回退、模型与导出同时失败时主错误可辨。
- [ ] T016 [US3] 对照反例完善 `internal/observability/trace.go` 的会话摘要、根目录边界和写入失败清理，核对 `internal/tools/registry.go` 的字段筛选与 `internal/engine/loop.go` 的脱敏诊断。

## 6　回归与交接

- [ ] T017 依照 [quickstart.md](quickstart.md)，在模块根运行 `go test -race ./internal/observability ./internal/tools ./internal/engine`、`go build ./cmd/claw` 和 `go test ./...`。核对实际运行的测试与退出结果。
- [ ] T018 按 [quickstart.md](quickstart.md) 回传候选提交和 Tree、命令结果、路径格式、脱敏实测树及等待区间判读（SC-004）。只提交相关源码、测试和本规格。

## 依赖与执行顺序

准备 → 共用节点与导出 → US1 → US2、US3 → 回归与交接。先验证双读这个最小场景，再逐一补齐失败与隔离用例。各阶段先验证新增测试能发现对应缺陷。US1 的 T006 与 T007、US2 的 T011 与 T012、US3 的 T014 与 T015 可分别并行。共享文件的实现顺序整合。

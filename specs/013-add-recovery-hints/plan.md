# 工具失败后的恢复建议 · 实施方案

STON-81 · v1 · 2026-12-18 · `agent/lead/ston-81` · [需求](spec.md) · 基线 `e7906f38892cb3f5ac719c0659a972325c59d242`

## Summary

在分发端保留可诊断的失败结果，在引擎构造观察消息时追加建议。原调用与原结果留在同一执行点，便于第 15 讲接入。

## Technical Context

Go 1.25 单模块，现有 `tools`、`internal/context`（包名 `session`）、`engine` 与内存会话。使用标准库和现有测试替身，离线运行。沿用工作区隔离、命令白名单、30 秒上限及父上下文、8000 字节输出预览、每轮任务八次工具调用上限和会话压缩策略。规则只扫描本次输入，不执行额外 I/O。

## Constitution Check

设计前后均核对 `.specify/memory/constitution.md`，文件仍是未填模板。按 [spec.md](spec.md) 与现有测试约束执行。没有新依赖、额外权限、协议变更或持久存储。

## Project Structure

| 位置 | 变更与验证 |
| --- | --- |
| `internal/context/recovery.go` | 实现零值可用、无状态的 `RecoveryManager.AnalyzeAndInject(toolName, rawError string) string`，按[规则表](contracts/recovery.md)匹配。用 `TestRecovery` 验证 FR-001、FR-002。 |
| `internal/engine/loop.go` | 在 `executeBatch` 中，`result := registry.Execute(ctx, call)` 后另取 `finalOutput`，仅当 `result.IsError` 才处理。保持 Reporter 使用 `preview(result.Output)` 和原标志。原槽位写入 `RoleUser`、`call.ID` 和完整 `finalOutput`，批末仍按组入 Session。用 `TestRecoveryInRun` 验证 FR-003、FR-005。 |
| `internal/tools/read_file.go`、`registry.go` | 在已通过路径校验的实际文件操作处识别 `fs.ErrNotExist`、`fs.ErrPermission`，仅输出固定安全类别。信息不足时维持现有通用失败。保留编辑哨兵与工具名的联合判断。 |
| `internal/tools/bash.go`、`registry.go` | 沿用 `BashError` 和受限输出缓冲。非零退出或超时时保留失败类别、可展示的诊断片段与真实截断状态。仍返回非空错误，分发保持 `IsError=true`。用 `TestBashExitStatus` 验证 FR-004。 |

## 设计与验证顺序

1. 根据[现状分析](research.md)和[结果契约](contracts/recovery.md)在同一版本核对规则与真实输出。未识别情况完整透传已有分发结果。
2. 先实现 US1，验证过期片段、重读、唯一替换及并发逆序。修订 `internal/engine/resume_plan_test.go` 的失败历史断言，同时保留原结果、预览、待办未勾选和重读校验。
3. 接通 US2 中路径、权限和命令诊断，按[数据约束](data-model.md)测试失败与紧随的成功。调整 `internal/tools/read_file_test.go` 与 `bash_test.go` 中已改变的预期，保留隐私与拒绝执行断言。
4. 按[离线指南](quickstart.md)跑指定测试并回传首个失败样本。完整任务和依赖见 [tasks.md](tasks.md)。

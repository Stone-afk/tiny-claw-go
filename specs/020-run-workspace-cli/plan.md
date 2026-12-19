# Implementation Plan · 在指定工作区执行终端任务

STON-90 v1 · 2026-12-19 · `agent/lead/ston-90` · [规格](spec.md) · [基线与取舍](research.md)

## Summary

以第 20 讲交付提交 `ef858f42203e7203b7b3b4eeb4764b4fbac62e60` 为基线。将终端入口接到现有引擎，用脚本模型和限定命令验证同一条任务路径。正式入口只接真实模型，保留独立的 bench 入口。

## Technical Context

- Go 1.25，复用标准库、项目现有 Provider 和工具。离线验收需支持 `-race`，临时模块只依赖标准库。
- 每次 CLI 调用接收一个任务，使用进程内会话和工作区文件。沿用现有工具次数、取消、输出限制和路径防护。
- 真实配置按 [CLI 契约](contracts/cli.md) 解析。本轮只验证构造、编译和离线路径，禁用付费请求。

## Constitution Check

项目宪章仍为未填写的模板。设计前核对 STON-90 五项要求。设计后复查同一工作区、受限命令、单次导出、双重验证及保留 bench 五项，均有对应任务。未增加依赖、服务或新的持久化格式。

## Project Structure

[数据与状态](data-model.md)、[验收指南](quickstart.md)、[任务](tasks.md) 及质量清单位于 `specs/020-run-workspace-cli/`。

| 位置 | 责任 |
| --- | --- |
| `cmd/claw/main.go`、`cmd/claw/reporter.go` | 参数、真实配置、资源生命周期、终端进度、回答与账单 |
| `cmd/claw/main_test.go`、`cmd/claw/counter_test.go`、`cmd/claw/fixture_test.go`、`cmd/claw/resume_test.go` | 入口回归、脚本、命令限制、临时模块和证据核对 |
| `internal/engine/loop.go`、`internal/context/session.go` | 沿用现有循环、Trace 与工作记忆，只有断点反例失败才修正 |
| `cmd/bench`、`internal/eval` | 保留既有功能，作为回归对照 |

## 方案与验收映射

### US1 · 入口与资源归属（FR-001、FR-002、FR-006）

1. `main` 提供上下文、输出和正式工厂，负责退出码适配。`run(args, dependencies)` 用独立 FlagSet 解析并检查目录。有效任务保留原文。无效输入在创建模型前失败。
2. 规范化为绝对目录，校验存在且为目录。按配置构造 Provider。依次绑定 Session、CostTracker、主 Registry、Engine、TerminalReporter。所有工具、会话和追踪使用同一根目录。逐个登记关闭操作，初始化中断也释放句柄。
3. 注册 `read_file`、`write_file`、`edit_file` 和受限 `bash`。调用 `NewAgentEngine(tracker, registry, dir, false, true)`，再用 `Handle` 递交一次原文。终端答复与进度分流，失败时也汇总已记录的费用。让旧演示测试显式调用演示辅助函数，调整已被三参数契约取代的入口断言，保留路径防护、协议、账单和清理回归。

### US2 · 首次修复（FR-003、FR-004、FR-006）

- `TestCLICounterRepair` 在 `t.TempDir()` 生成独立的 `go.mod`、`count.go`、`count_test.go`。多个 goroutine 对共享整数合计执行 1000 次无同步递增，用 WaitGroup 等待。测试固定断言返回 1000。
- 仅测试注入脚本 Provider 和同名命令工具。按回执 ID、结果和实际测试证据推进，依次列举文件、读源码、写计划、写待办、初测、编辑源码、复测、勾选，再无工具总结。一次只选 Mutex 或 atomic.Add，保留原断言及模块文件。
- 测试侧直接用目录枚举和固定参数的 `exec.CommandContext`。在临时目录运行，设置超时并隔离外部模块和网络下载。记录两次独立退出码及诊断，区分真实竞争、编译失败与超时。首轮须非零且含 `WARNING: DATA RACE`，复测须退出 0 且无竞争、计数断言通过。复测未通过时脚本不勾选。禁止把原始路径或完整输出写入 Trace。
- 解析新增 JSON，核对调用顺序、失败及成功的工具状态、结束时间和根节点。按实际报告用量复算 CNY，对照终端汇总。

### US3 · 恢复与异常（FR-005、FR-006）

- 使用新的会话管理器和 Provider，预置带人工标记的计划及部分完成的待办。根据启动快照先读两份原件，跳过已完成步骤。断言无覆盖调用，计划逐字节相同，已完成项保留，费用独立。
- 以超长历史覆盖窗口切入工具回执和助手消息的情况。保证调用与回执配对，必要时仅修正请求副本并重新核算预算。
- 模拟运行中模型失败，断言非零、费用保留、失败根节点已闭合。由现有 `Engine.Run` 独占导出，每次按运行前后的文件差集计数。参数错误或无合法目录时尚未创建任务，不越界另存。

### 交付（FR-007）

按验收指南回传构建、竞态回归、临时项目两次实测、离线 bench 对照、脱敏账单与追踪样例。开发及两位 QA 分用独立 worktree，按同一提交或 Tree 独测和双向交叉复验。

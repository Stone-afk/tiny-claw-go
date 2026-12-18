# 工具失败后的恢复建议 · 开发任务

STON-81 · v1 · [需求](spec.md) · [方案](plan.md) · 根目录为 Go 模块。带 [P] 的同组工作可在前置项完成后并行。

## 第一阶段 · 准备

- [ ] T001 在独立 Git worktree 核对本目录的 `spec.md`、`plan.md`、`tasks.md` 版本及 `go.mod`，按 `quickstart.md` 确认离线测试环境。

## 第二阶段 · 公共契约

- [ ] T002 对照 `contracts/recovery.md` 核对 `internal/tools/registry.go` 的原错误和 `internal/engine/loop.go` 的观察入队点，区分工具内部错误、分发文本与预览。

## 第三阶段 · US1 过期编辑修复（P1）

独立验收 AC-01 至 AC-03。三次操作只改写一次，逆序读取仍配对，成功与未知结果无新增提示。

- [ ] T003 [P] [US1] 在 `internal/context/recovery_test.go` 编写表驱动 `TestRecovery`，覆盖七类正例、空错误、未知工具、同词异工具、通用失败和多特征优先级，核对原文与提示次数（FR-001、FR-002）。
- [ ] T004 [P] [US1] 在 `internal/engine/recovery_test.go` 编写 `TestRecoveryInRun`，用临时目录、真实编辑和读取、假 Provider 验证失败后文件未动、重读数据决定第二次编辑、最终字节及调用总数。记录第 15 讲首次失败样本，遵守 `data-model.md` 的 `ToolCall.Arguments`（FR-005）。
- [ ] T005 [US1] 在 `internal/context/recovery.go` 实现无状态规则选择和单次追加，遵守 `data-model.md` 的 `ToolCall.Name`、`ToolResult.Output`（FR-001、FR-002）。
- [ ] T006 [US1] 在 `internal/engine/loop.go` 接入失败分支，遵守 `data-model.md` 的 `ToolCall.ID`、`ToolCall.Arguments`、`ToolResult.IsError`、`Message.Role`、`Message.ToolCallID`、`Message.Content`。区分 Reporter 预览与完整会话，原始调用与结果可直接交接（FR-003、FR-005）。
- [ ] T007 [US1] 在 `internal/engine/recovery_test.go` 核对成功文本酷似错误、未知失败、逆序读取、超长预览及无重放。在 `internal/engine/resume_plan_test.go` 分别断言原错误与增强历史，保留原有重读及未勾选验证（FR-002、FR-003、FR-005）。

## 第四阶段 · US2 命令与文件诊断（P1）

独立验收 AC-04 至 AC-06。命令非零退出与超时有可核对的诊断，权限拒绝和路径错误给出不同建议。

- [ ] T008 [P] [US2] 在 `internal/tools/bash_test.go` 添加 `TestBashExitStatus`，通过测试 Runner 运行仅非零退出的无害命令。表测有输出的失败、超时、正常退出、取消、截断和私密片段。逐例核对调用次数、输出与标志（FR-004、FR-005）。
- [ ] T009 [P] [US2] 在 `internal/tools/read_file_test.go` 区分文件缺失、权限拒绝和不可判定的失败，保留路径边界测试。在 `internal/tools/registry_test.go` 检查未知错误仍脱敏（FR-001、FR-004）。
- [ ] T010 [US2] 在 `internal/tools/bash.go` 保留有界失败诊断和类型，在 `internal/tools/read_file.go` 保留可确定的文件错误类别。在 `internal/tools/registry.go` 按 `data-model.md` 的 `ToolResult.ToolCallID`、`ToolResult.IsError`、`ToolResult.Output` 映射诊断，按新契约精确更新旧测试预期（FR-004）。
- [ ] T011 [US2] 在 `internal/engine/recovery_test.go` 将实际分发的路径、权限、命令不存在、语法和超时结果送入引擎验证。区分受控模拟和真实执行，验证普通非零退出不猜原因、随后成功、无重放（FR-001、FR-002、FR-004、FR-005）。

## 第五阶段 · 回归与交接

- [ ] T012 按 `quickstart.md` 运行三个指定测试、`go test -race ./internal/context ./internal/engine ./internal/tools` 和 `go test ./...`。逐项核对 `spec.md` 的 SC-01 至 SC-03，在工单交付候选提交、Tree SHA、测试证据和合成的首次失败调用名、参数、原始结果。

## 依赖与交付顺序

T001 → T002。US1 的 T003 与 T004 可并行，随后 T005 → T006 → T007，先验证最小可用的编辑恢复流程。US2 的 T008 与 T009 可并行，随后 T010。T011 依赖 T006 与 T010。T007、T011 均通过后执行 T012。

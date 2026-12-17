# Implementation Plan · 每次任务加载工作区规则与技能

**Branch** `agent/lead/ston-75`　 **Date** 2026-12-17　 **Spec** [需求规格](spec.md)

**Input** STON-75，FR-001 至 FR-005。以已验证的共用提交 `86f4bc117c9387ecc22a7cebebc6c3a018ca72eb` 为后续实现基线。

## Summary

在普通 CLI 入口指定工作区，在引擎进入规划或执行之前组装一次消息。将扫描与解析收在独立的提示词包里。保留现有工具注册、调度、预算及逐任务报告。每项技能按名称、描述、完整正文排列，全部条目进入唯一的系统消息。

## Technical Context

| 项目 | 方案 |
| --- | --- |
| 语言与依赖 | Go 1.25，沿用标准库和现有 `go.yaml.in/yaml/v3`。不新增依赖或服务。 |
| 输入与存储 | 本地工作区只读，快照仅存在于一次调用的历史里。没有进程全局缓存。 |
| 范围与开销 | 每次未取消的任务至多遍历一次技能目录，收集 n 条候选路径后排序，排序开销为 O(n log n)。读取与拼接的开销随文件总长度线性增长。后续轮次不再扫描。 |
| 验证 | Go 临时目录、假 Provider、现有工具与报告测试，全部可离线运行。 |
| 兼容性 | 维持 `Run(ctx, userPrompt, reporter)`、两种模型协议及原有示例。规则不改变工具能力。 |

## Constitution Check

设计前核对 `.specify/memory/constitution.md`，该文件仍为未填写模板，没有生效的额外条款。设计后按已有接口复核，未引入外部服务、额外工具权限或运行时共享状态。加载正文无需模型另行请求。

## Project Structure

### Documentation

[取舍依据](research.md)、[数据约束](data-model.md)、[文件约定](contracts/workspace.md)、[离线验收](quickstart.md)、[任务清单](tasks.md)与[规格检查](checklists/requirements.md)均在 `specs/009-compose-workspace-prompt/`。

### Source Code

| 位置 | 改动与约束 |
| --- | --- |
| `cmd/claw/main.go`、`cmd/claw/feishu_demo.go` | 普通终端传 `./workspace`。演示入口用空工作区禁用加载，已有样例工具仍持有各自的临时根。不要将日志标签或临时绝对路径当作规则来源。 |
| `internal/prompt/composer.go` | 提供 `Build(workDir string) schema.Message`。保留内置规则。空字符串在路径清理前直接返回。先检查根本身，再使用 `os.OpenRoot` 约束读取，逐级排除链接，检查普通文件并及时关闭句柄。 |
| `internal/prompt/composer.go` 中的技能读取 | 递归发现精确文件名，按完整相对路径排序，读取独立分隔行内的 YAML 映射。校验名称与描述后，从同一缓冲流读完正文，再按[数据约束](data-model.md)追加完整条目。单条失败时跳过该条，不拼接残片。 |
| `internal/engine/loop.go` | 先检查取消，再在轮次循环外调用一次 Build，替换硬编码首条消息。紧随原始 User，沿用后续历史追加、取消、调用 ID、预算及 Reporter 回调。 |
| `internal/prompt/composer_test.go`、`internal/engine/engine_test.go`、`cmd/claw/main_test.go`、`cmd/claw/feishu_demo_test.go` | 按[离线验收](quickstart.md)观察实际请求、入口隔离和副作用。预取消用可观察的读取计数或等效测试证明。 |

## 正文实现与验收顺序

1. 先修订原有的正文缺席断言。缺工作区、无效来源、演示隔离和日志防泄露仍须验证。新增正文样例应能在共用版本上复现正文缺失。
2. 在 `internal/prompt/composer.go` 内复用已打开的文件及缓冲流。头部校验后读到文件末尾，结束行刚好位于文件末尾时正文为空。保留 Markdown 原文和条目次序，不重新打开文件，不新增配置或读取工具。
3. 用两个同名但正文不同的技能验证路径顺序。用规划开关、正文单独变更和并发工作区验证每个 Run 的快照边界。用本机假服务核对发给模型的内容，同时检查日志、工具调用和演示输出。
4. 在 `README.md` 明示普通任务会把所有有效正文随请求发送给模型。只用脱敏样本做离线验证。两名 QA 对最终候选独立测试并交叉复验，先前提交的结论只适用于共用阶段。
5. 核对待推历史、受测 Tree 与目标分支。若正文引发回归，停止放行，以共用版本为对照定位差异，修复后重验。

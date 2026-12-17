# Implementation Plan · 每次任务加载工作区规则与技能

**Branch** `agent/lead/ston-75`　 **Date** 2026-12-17　 **Spec** [需求规格](spec.md)

**Input** STON-75，FR-001 至 FR-004。基线为 `origin/main` 的 `fcf0a9a41a194a288933354e307077b11bb29d87`。

## Summary

在普通 CLI 入口指定工作区，在引擎进入规划或执行之前组装一次消息。将扫描与解析收在独立的提示词包里。保留现有工具注册、调度、预算及逐任务报告。共用阶段只向模型提供名称和描述，正文选择单独验收。

## Technical Context

| 项目 | 方案 |
| --- | --- |
| 语言与依赖 | Go 1.25，沿用标准库和现有 `go.yaml.in/yaml/v3`。不新增依赖或服务。 |
| 输入与存储 | 本地工作区只读，快照仅存在于一次调用的历史里。没有进程全局缓存。 |
| 范围与开销 | 每次未取消的任务至多遍历一次技能目录，收集 n 条候选路径后排序，排序开销为 O(n log n)。后续轮次不再扫描。 |
| 验证 | Go 临时目录、假 Provider、现有工具与报告测试，全部可离线运行。 |
| 兼容性 | 维持 `Run(ctx, userPrompt, reporter)`、两种模型协议及原有示例。规则不改变工具能力。 |

## Constitution Check

设计前核对 `.specify/memory/constitution.md`，该文件仍为未填写模板，没有生效的额外条款。设计后按已有接口复核，未引入外部服务、额外工具权限或运行时共享状态。正文加载不属于本次共用设计的授权范围。

## Project Structure

### Documentation

[取舍依据](research.md)、[数据约束](data-model.md)、[文件约定](contracts/workspace.md)、[离线验收](quickstart.md)、[任务清单](tasks.md)与[规格检查](checklists/requirements.md)均在 `specs/009-compose-workspace-prompt/`。

### Source Code

| 位置 | 改动与约束 |
| --- | --- |
| `cmd/claw/main.go`、`cmd/claw/feishu_demo.go` | 普通终端传 `./workspace`。演示入口用空工作区禁用加载，已有样例工具仍持有各自的临时根。不要将日志标签或临时绝对路径当作规则来源。 |
| `internal/prompt/composer.go` | 提供 `Build(workDir string) schema.Message`。保留内置规则。空字符串在路径清理前直接返回。先检查根本身，再使用 `os.OpenRoot` 约束读取，逐级排除链接，检查普通文件并及时关闭句柄。 |
| `internal/prompt/composer.go` 中的技能读取 | 递归发现精确文件名，按完整相对路径排序，读取独立分隔行内的 YAML 映射。字段按[数据约束](data-model.md)处理。单条损坏仅跳过该条，不用正文补头部。 |
| `internal/engine/loop.go` | 先检查取消，再在轮次循环外调用一次 Build，替换硬编码首条消息。紧随原始 User，沿用后续历史追加、取消、调用 ID、预算及 Reporter 回调。 |
| `internal/prompt/composer_test.go`、`internal/engine/engine_test.go`、`cmd/claw/main_test.go`、`cmd/claw/feishu_demo_test.go` | 按[离线验收](quickstart.md)观察实际请求、入口隔离和副作用。预取消用可观察的读取计数或等效测试证明。 |

## 集成与验收顺序

1. 从上述主线和本规格提交开始。旧试作 `c430d8e` 只供比对，按现有接口移植相关逻辑。排除旧版 `004-compose-workspace-prompt`、本机 IDE 及无关忽略规则。
2. 首先验收普通任务可读取本项目约定。随后验证多轮、跨任务和错误隔离。独立 QA 在同一候选版本交换用例复验。旧基线结果不可直接用于新版本。
3. 正文策略由创建人选定。主管架构师据此同步修订三份文档，再交开发。全量方案需加入每条正文并验证快照。按需方案需先约定选择标识、只读权限和找不到条目的行为。不得同时启用两套策略。
4. 合并前核对实际变更列表与受测版本。出现回归时停在当前分支，只撤回本功能相关变更，以既有内置规则和演示隔离为回归对照。

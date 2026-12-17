# Tasks · 每次任务加载工作区规则与技能

**依据** [需求规格](spec.md) · [实施计划](plan.md) · [数据约束](data-model.md) · [离线验收](quickstart.md)

T001 至 T014 记录共用阶段，提交 `86f4bc1` 的独立测试及交叉复验均通过。新增正文行为另行测试。路径均以项目根为起点。标有 `[P]` 的同组任务可以分开执行。

## Phase 1 · 准备

- [x] T001 在独立工作树核对 `specs/009-compose-workspace-prompt/spec.md`、`plan.md`、`tasks.md` 同版且包含主线 004 至 008 的功能，记录基线 SHA 和离线回归结果。

## Phase 2 · 公共前提

- [x] T002 核对 `cmd/claw/main.go`、`cmd/claw/feishu_demo.go` 和 `internal/engine/loop.go` 所有入口，区分普通工作区、演示标签和临时工具根。保留现有 Reporter 与注册表接口。
- [x] T003 在 `internal/prompt/composer.go` 建立只读根目录和内置规则回退逻辑，落实 data-model.md 的 `Workspace.root`，空路径在清理前返回，排除链接根并关闭目录句柄。

## Phase 3 · User Story 1 · 指定项目的首轮规则（P1）

**目标** 普通任务首轮按项目组装，空目录可运行。**独立验收** AC-01、AC-02，核对 SC-001 和 SC-003 的缺目录样例。

- [x] T004 [P] [US1] 在 `internal/prompt/composer_test.go` 按文件约定建立路径、名称逆序的样本及无规则对照，核对内置规则、项目规则和条目。该阶段只列元数据，正文预期由 T016 更新。
- [x] T005 [P] [US1] 在 `cmd/claw/main_test.go` 通过本机假服务检查普通入口的首轮请求，区分启动目录、工作区和缺目录，原任务包含引号与换行。
- [x] T006 [US1] 在 `internal/prompt/composer.go` 读取项目文本和嵌套技能，按 data-model.md 的 `Workspace.rules`、`Skill.path`、`Skill.name`、`Skill.description` 校验并排序，落实 FR-001、FR-003。
- [x] T007 [US1] 在 `cmd/claw/main.go` 和 `cmd/claw/feishu_demo.go` 中只给普通 CLI 指定 `./workspace`。在 `internal/engine/loop.go` 首次取消检查后、循环前按 data-model.md 的 `Snapshot.system`、`Snapshot.user` 建立历史，运行 T004、T005。

## Phase 4 · User Story 2 · 同次固定、下次刷新（P1）

**目标** 轮中改文件不影响运行中的任务。**独立验收** AC-03、AC-04，核对 SC-002、SC-003。

- [x] T008 [P] [US2] 在 `internal/engine/engine_test.go` 用假 Provider 留存每轮历史副本。首轮后替换规则和描述，覆盖开关规划、原始任务、唯一 System、调用 ID 和下一次运行。
- [x] T009 [P] [US2] 在 `internal/engine/loop_test.go` 增加预取消反例，用可观测的加载入口断言零次加载、零次模型请求、零次工具执行。
- [x] T010 [US2] 在 `internal/engine/loop.go` 验证并落实 FR-002，取消检查早于组装，快照只属于当前 Run。以 T008、T009 和已有预算、并发、Reporter 测试验证行为。

## Phase 5 · User Story 3 · 跳过错误来源，保持权限（P1）

**目标** 无效文件只影响自身，演示保持隔离。**独立验收** AC-05、AC-06，核对 SC-003。

- [x] T011 [P] [US3] 在 `internal/prompt/composer_test.go` 覆盖内外链接、断链、非普通文件、不可读项、重复键、同名技能、损坏头部及正常兄弟文件，对比加载前后的目录和文件内容。
- [x] T012 [P] [US3] 在 `cmd/claw/main_test.go`、`cmd/claw/feishu_demo_test.go` 放置演示标签同名目录作为诱饵，断言未载入规则。用原样例确认工具定义、回报和读取顺序不变。
- [x] T013 [US3] 在 `internal/prompt/composer.go` 落实 FR-001、FR-003、FR-004 的逐级链接、普通文件与头部校验。对照 T011、T012 验证单项失败仍保留其他条目，加载不触发工具。

## Phase 6 · 共用阶段验收与正文设计

- [x] T014 在 `README.md` 说明共用阶段的入口、文件格式、加载时机和演示隔离。依据 `specs/009-compose-workspace-prompt/quickstart.md` 核对共用用例及候选版本。
- [x] T015 由主管更新 `specs/009-compose-workspace-prompt/spec.md`、`plan.md` 和 `tasks.md`，保留共用阶段的工作区、快照、顺序和权限约束，按课程示例增加 FR-005 全量正文及验收步骤。

## Phase 7 · User Story 4 · 首轮包含全部有效技能的步骤（P1）

**目标** 在一条系统消息中完整呈现每个有效技能的步骤，无需额外请求或工具。**独立验收** AC-07、AC-08、AC-09，对应 SC-002、SC-003、SC-004。旧 T016 的最终验证拆分为以下任务，全部完成后再验收。

- [ ] T016 [P] [US4] 在 `internal/prompt/composer_test.go` 将有效正文缺席的断言改为精确比对。覆盖重名、空正文、分隔行、缩进、跨缓冲区长文本、无末尾换行和并发工作区。无效条目、链接及大小写错误的正文仍须缺席。
- [ ] T017 [P] [US4] 在 `internal/engine/engine_test.go` 扩展 TestWorkspaceSnapshotPerRun。保留规则与描述的刷新用例，另测只替换正文，分别核对规划开关下的首轮、后续请求、下次任务、加载次数和调用 ID。
- [ ] T018 [P] [US4] 在 `cmd/claw/main_test.go` 扩展 TestCLIWorkspacePrompt。验证假服务实际收到有序的 A1 和 B1，终端与日志不额外显示正文，权限不扩大。保留外层诱饵、原文、缺目录及工具零执行断言。
- [ ] T019 [US4] 在 `internal/prompt/composer.go` 按 data-model.md 的 `Skill.body` 与 `Snapshot.system` 实现 FR-005。复用读头部的缓冲流，完整读完再追加条目。验证 T016 至 T018 先在共用实现上失败，再在新版上通过。
- [ ] T020 [US4] 修订 `README.md` 的技能示例和模型可见范围，说明正文随每次任务组装、同一次任务不重读、下次任务刷新，以及加载本身不执行操作。

## Phase 8 · 最终验证

- [ ] T021 按 `specs/009-compose-workspace-prompt/quickstart.md` 执行定向、全量、race、vet、build 和离线演示，核对 `git diff --check` 与文件清单，报告完整提交及 Tree。
- [ ] T022 按 `specs/009-compose-workspace-prompt/spec.md` 对同一候选执行双 QA 独立测试和交叉复验。核对 FR-001 至 FR-005、四份证据、受测 Tree 和待推历史。任何变更先复验。

## Dependencies & Execution Order

T001 → T002 → T003 → US1 → US2 与 US3 → T014 → T015 → US4 → T021 → T022。测试可按下表并行编写。以同一候选合并验证结果。

| 阶段 | 可并行 | 后续 |
| --- | --- | --- |
| US1 | T004 与 T005 | T006 → T007 |
| US2 | T008 与 T009 | T010 |
| US3 | T011 与 T012 | T013 |
| US4 | T016、T017 与 T018 | T019 → T020 |

## Implementation Strategy

在已验证的工作区加载基础上，先用正文断言区分新旧行为，再补齐加载与文档。有效正文应出现在模型输入中，错误来源、日志和演示隔离仍按原有边界检查。只有新版的独立测试和交叉复验可以用于最终验收。

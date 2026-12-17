# Tasks · 每次任务加载工作区规则与技能

**依据** [需求规格](spec.md) · [实施计划](plan.md) · [数据约束](data-model.md) · [离线验收](quickstart.md)

本清单跟踪基于 `fcf0a9a` 的集成版本。旧试作的测试结果不能勾选下列任务。路径均以项目根为起点。标有 `[P]` 的同组任务可以分开执行。

## Phase 1 · 准备

- [ ] T001 在独立工作树核对 `specs/009-compose-workspace-prompt/spec.md`、`plan.md`、`tasks.md` 同版且包含主线 004 至 008 的功能，记录基线 SHA 和离线回归结果。

## Phase 2 · 公共前提

- [ ] T002 核对 `cmd/claw/main.go`、`cmd/claw/feishu_demo.go` 和 `internal/engine/loop.go` 所有入口，区分普通工作区、演示标签和临时工具根。保留现有 Reporter 与注册表接口。
- [ ] T003 在 `internal/prompt/composer.go` 建立只读根目录和内置规则回退逻辑，落实 data-model.md 的 `Workspace.root`，空路径在清理前返回，排除链接根并关闭目录句柄。

## Phase 3 · User Story 1 · 指定项目的首轮规则（P1）

**目标** 普通任务首轮按项目组装，空目录可运行。**独立验收** AC-01、AC-02，核对 SC-001 和 SC-003 的缺目录样例。

- [ ] T004 [P] [US1] 在 `internal/prompt/composer_test.go` 按文件约定建立路径、名称逆序的样本及无规则对照，断言内置规则、项目规则、条目与正文缺席。
- [ ] T005 [P] [US1] 在 `cmd/claw/main_test.go` 通过本机假服务检查普通入口的首轮请求，区分启动目录、工作区和缺目录，原任务包含引号与换行。
- [ ] T006 [US1] 在 `internal/prompt/composer.go` 读取项目文本和嵌套技能，按 data-model.md 的 `Workspace.rules`、`Skill.path`、`Skill.name`、`Skill.description` 校验并排序，落实 FR-001、FR-003。
- [ ] T007 [US1] 在 `cmd/claw/main.go` 和 `cmd/claw/feishu_demo.go` 中只给普通 CLI 指定 `./workspace`。在 `internal/engine/loop.go` 首次取消检查后、循环前按 data-model.md 的 `Snapshot.system`、`Snapshot.user` 建立历史，运行 T004、T005。

## Phase 4 · User Story 2 · 同次固定、下次刷新（P1）

**目标** 轮中改文件不影响运行中的任务。**独立验收** AC-03、AC-04，核对 SC-002、SC-003。

- [ ] T008 [P] [US2] 在 `internal/engine/engine_test.go` 用假 Provider 留存每轮历史副本。首轮后替换规则和描述，覆盖开关规划、原始任务、唯一 System、调用 ID 和下一次运行。
- [ ] T009 [P] [US2] 在 `internal/engine/loop_test.go` 增加预取消反例，用可观测的加载入口断言零次加载、零次模型请求、零次工具执行。
- [ ] T010 [US2] 在 `internal/engine/loop.go` 验证并落实 FR-002，取消检查早于组装，快照只属于当前 Run。以 T008、T009 和已有预算、并发、Reporter 测试验证行为。

## Phase 5 · User Story 3 · 跳过错误来源，保持权限（P1）

**目标** 无效文件只影响自身，演示保持隔离。**独立验收** AC-05、AC-06，核对 SC-003。

- [ ] T011 [P] [US3] 在 `internal/prompt/composer_test.go` 覆盖内外链接、断链、非普通文件、不可读项、重复键、同名技能、损坏头部及正常兄弟文件，对比加载前后的目录和文件内容。
- [ ] T012 [P] [US3] 在 `cmd/claw/main_test.go`、`cmd/claw/feishu_demo_test.go` 放置演示标签同名目录作为诱饵，断言未载入规则。用原样例确认工具定义、回报和读取顺序不变。
- [ ] T013 [US3] 在 `internal/prompt/composer.go` 落实 FR-001、FR-003、FR-004 的逐级链接、普通文件与头部校验。对照 T011、T012 验证单项失败仍保留其他条目，加载不触发工具。

## Phase 6 · 集成与交付

- [ ] T014 在 `README.md` 说明普通入口、文件格式、加载时机、样例隔离和当前正文能力。执行 `specs/009-compose-workspace-prompt/quickstart.md` 的离线回归并记录实际用例和版本。
- [ ] T015 由主管在创建人选定正文策略后更新 `specs/009-compose-workspace-prompt/spec.md`、`plan.md` 和 `tasks.md`，保留 FR-001 至 FR-004，新增选定方案的正文验收及实施任务。未确认时停在共用阶段。
- [ ] T016 在选定策略的实现完成后，依据 `specs/009-compose-workspace-prompt/quickstart.md` 和新增正文场景执行全量回归。双 QA 在各自工作树核对同一候选、独立测试并交换反例，记录 SHA、结论和证据。核对待推历史不含 IDE 文件和重复规格。

## Dependencies & Execution Order

T001 → T002 → T003 → US1 → US2 与 US3 → T014。T015 依赖正文选择，可以在选择到达时提前执行。T016 依赖 T014、T015 及选定方案的实现。

| 阶段 | 可并行 | 后续 |
| --- | --- | --- |
| US1 | T004 与 T005 | T006 → T007 |
| US2 | T008 与 T009 | T010 |
| US3 | T011 与 T012 | T013 |

## Implementation Strategy

先以 US1 验证一次普通任务的完整输入。之后 US2 验证多轮行为，US3 验证异常与副作用。三组通过只代表共用部分完成。正文选择、实现和同版复验均完成后，才能按完整需求验收。

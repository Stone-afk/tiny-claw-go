# STON-80 开发与验证任务

v1 · 2026-12-18 · [需求](spec.md) · [方案](plan.md) · [接口](contracts/plan-mode.md)

## 1 准备

- [ ] T001 在独立工作树核对规格提交及其父提交，检查 `go.mod` 和 `internal/context/compactor.go`，记录原始回归结果。避免带入本地 IDE 设置和配置。

## 2 基础

- [ ] T002 在 `internal/engine/engine_test.go` 核对可复用的模型替身和记录方式，明确新用例如何从实际请求、工具结果和历史三处取证。

## 3 US1 按需留存进度（P1，FR-01、FR-02）

独立验证开关、默认路径及空工作区首次创建。以 SC-01 为准。

- [ ] T003 [P] [US1] 在 `internal/context/composer_test.go` 添加 `TestPlanModePrompt`，比较开关前后系统提示，检查项目规则、技能与四种记录状态。
- [ ] T004 [P] [US1] 在 `cmd/claw/main_test.go` 用离线请求验证默认入口和显式开关对应的工作区、工具集、首次建档顺序与目录保留。
- [ ] T005 [US1] 在 `internal/context/composer.go` 复用 `internal/prompt/composer.go` 的提示，按 [data-model.md](data-model.md) 的 `Plan.body`、`Todo.items` 加入首次创建与验收指令。
- [ ] T006 [US1] 在 `internal/engine/loop.go` 和 `cmd/claw/main.go` 根据 [data-model.md](data-model.md) 传递 `AgentEngine.PlanMode` 和 `Session.WorkDir`，更新所有构造调用及 `internal/feishu/bot_test.go`，确保工具随运行关闭。

## 4 US2 空历史续做（P1，FR-02、FR-03、FR-06）

独立验证相同目录两次启动与未勾选恢复。以 SC-02、SC-03 为准。

- [ ] T007 [P] [US2] 在 `internal/engine/resume_plan_test.go` 添加 `TestResumePlan`，用 `t.TempDir()` 和真实工具完成颜色表两次启动，断言全新管理器和引擎、空历史、读写顺序、人工修改、计划不变、两项勾选及表格只生成一次。
- [ ] T008 [P] [US2] 在 `internal/context/composer_test.go` 补充只剩任一文件、不可读、证据冲突、已有产物和全完成时的处理约定。
- [ ] T009 [US2] 在 `internal/context/composer.go` 完善按 [data-model.md](data-model.md) 的 `Plan.body`、`Todo.items` 先读、补缺、检查首个未完成项、验后单项勾选与歧义报告，禁止根据通用读取错误猜测缺失。
- [ ] T010 [US2] 在 `internal/engine/resume_plan_test.go` 复现产物已写未勾、核验不符、单文件补全与信息不足，核对真实读回先于编辑、原件未被覆盖及失败未误勾。

## 5 US3 行动历史与协议（P2，FR-04、FR-05）

独立验证无工具、纯调用、正文带调用和编辑失败四条路径。以 SC-03、SC-04 为准。

- [ ] T011 [P] [US3] 在 `internal/provider/openai_test.go` 和 `internal/provider/anthropic_test.go` 覆盖 `TestAssistantToolOnly`，检验实际编码的空正文、多个调用及对应结果。
- [ ] T012 [P] [US3] 在 `internal/engine/engine_test.go`、`internal/engine/reporter_test.go` 和 `internal/engine/request_budget_test.go` 验证当轮传递、合并历史、原始行动展示、拒发与跨轮隔离。
- [ ] T013 [US3] 在 `internal/engine/loop.go` 按 [data-model.md](data-model.md) 的 `Message.Content`、`Message.ToolCalls`、`Message.ToolCallID` 组织请求和成组历史，校正 `cmd/claw/main.go` 离线模型的配对定位。
- [ ] T014 [US3] 依据 T011 检查 `internal/provider/openai.go` 与 `internal/provider/anthropic.go`，仅修正不满足协议的编码。在 `internal/engine/resume_plan_test.go` 验证编辑失败的原始输出和调用 ID 回到同一会话，勾选不变。

## 6 集成与复验

- [ ] T015 按 [quickstart.md](quickstart.md) 运行三个具名测试、指定三包详细测试与全量回归，回报结果、候选提交及 Tree、两轮生成次数和第 14 讲失败交接。
- [ ] T016 双 QA 各用独立工作树核对候选 Tree，按 [quickstart.md](quickstart.md) 分别覆盖用户流程与回归、边界与异常，交换结果后交叉复验。将版本、证据和结论回到 STON-80，换版后重新验证。

## 依赖与交付顺序

T001 → T002 → US1 → US2 与 US3 → T015 → T016。先跑通 US1 的最小建档流程，再验证恢复与消息配对。US1 的 T003 和 T004、US2 的 T007 和 T008、US3 的 T011 和 T012 各可并行。共享测试文件的 T010 与 T014 依次执行。三条场景全部完成后再提交候选复验。

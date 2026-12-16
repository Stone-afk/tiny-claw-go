# 任务清单 · 工具注册、分发与离线文件预览

STON-7 · 第 05 步 · 05-r0-v3.1 · 方案 C · 2026-12-16

输入为 [功能规格](spec.md) 与 [实施计划](plan.md)。以下均为待办。Go 工程师独占十个路径的集成写入权。按阶段完成后交同一候选，不拆分发布。每项记录预期、实际、命令、运行环境、退出码或返回值、脱敏证据和缺口。

## Phase 1 · 准备

- [ ] T001 在隔离副本核对 `specs/004-tool-registry/plan.md` 的登记基线与十个路径。将 `specs/004-tool-registry/spec.md`、`specs/004-tool-registry/plan.md`、`specs/004-tool-registry/tasks.md` 按回执原文集成，逐件复核 SHA-256。任务进度另记，不改动定稿。
- [ ] T002 核对 `cmd/claw/main_test.go` 的离线、配置与回环测试环境，准备隔离的合成数据。记录旧无参问候、显式回显和双协议回归基线，禁止读取真实配置或连接真实模型。

## Phase 2 · 共享接口准备

- [ ] T003 在 `internal/tools/registry.go` 声明计划第 1 节的 BaseTool 和 Registry 接口，保持既有枚举、执行签名。确认新增 Register 影响的两个测试替身和两个 CLI 实现。FR-001、FR-002。
- [ ] T004 [P] 在 `internal/tools/registry_test.go` 适配 stubRegistry，保持原有定义、成功与失败文本、原 ID 及错误位断言。AC-01-R。
- [ ] T005 [P] 在 `internal/engine/engine_test.go` 适配 registryStub，保留定义及执行回调、逐轮刷新、上下文与观察顺序断言。AC-01-R。

工具包和引擎包可单独验证。CLI 的两套旧实现由 T008 一次替换，接口过渡期间不产生交付候选。

## Phase 3 · US1 工具作者按名称更换实现（P1）

目标为可独立分发的真实表。以两个实例和带计数工具验证新旧实现与清单一致，保留现有显式输入和天气行为。

- [ ] T006 [P] [US1] 在 `internal/tools/registry_test.go` 先写真实表的隔离、同名一次记录、别名冲突、嵌套定义防污染、执行次数、原上下文及参数字节用例。补未知名称和带部分输出的错误，直接检查 F 失败后 G 成功。FR-001、FR-002、AC-01、AC-01-R、AC-03、SC-03。
- [ ] T007 [P] [US1] 在 `cmd/claw/main_test.go` 将 mockRegistry 的测试迁到真实表。保留观察替换和精确键反例，覆盖 TEXT、两键顺序、null、空串、额外大数、缺失或空白 city。FR-002、FR-007、FR-008、AC-01-R。
- [ ] T008 [US1] 在 `internal/tools/registry.go` 实现 NewRegistry、登记、枚举、按名执行、原 ID 和脱敏失败。随后在 `cmd/claw/main.go` 把 echo 与 get_weather 改成 BaseTool，按入口创建独立表，移除两个旧注册表。执行 T004 至 T007 的测试。FR-001、FR-002、FR-007、FR-008、AC-01、AC-01-R。

## Phase 4 · US2 文件使用者读取有界预览（P1）

目标为独立调用 read_file。直接检查工具结果和底层取回字节，无需启动 CLI。

- [ ] T009 [US2] 在 `internal/tools/read_file_test.go` 用 t.TempDir() 建 A、B、启动目录 C 和同名异文。覆盖计划第 2 节的参数、路径段、内外链接、缺失、真实无权、目录及无写端 FIFO 限时用例。逐次检查原 ID、错误位、G 恢复和文件不变。FR-003、FR-005、AC-03、SC-01、SC-03。
- [ ] T010 [US2] 在 `internal/tools/read_file_test.go` 逐行实现字节反例表。计数点位于文件和限量器之间，核对正文、提示与源字节数。补读错、取消、覆盖后关闭、二次构造失败和关闭后不能重开的断言。FR-004、FR-005、FR-010、AC-02、SC-02。
- [ ] T011 [US2] 在 `internal/tools/read_file.go` 实现构造、定义、Close 和路径校验。所有目标访问走同一 os.Root。先查普通文件，再只读非阻塞打开，复核类型与身份，安排逐次关闭。FR-003、FR-010、AC-03、SC-01、SC-02。
- [ ] T012 [US2] 在 `internal/tools/read_file.go` 按计划第 2 节实现 8001 字节限读、8000 字节正文、同句柄长度判定、非法编码整次拒绝和提示。执行 T009、T010，复核真实权限与访问证据。FR-004、FR-005、AC-02、AC-03、SC-02。

## Phase 5 · US3 运行者验证离线闭环和协议隔离（P1）

目标为无参读本次标记，显式参数只回显，两种协议只调天气。用独立进程、假模型回放和回环服务分别验证。

- [ ] T013 [P] [US3] 在 `internal/engine/engine_test.go` 用真实表补同批 F、G 及下一轮观察，保留空计划、夹带工具、规划失败和历史隔离。测两处取消、缺 ID 或名称、第八项失败后终答和第九项不执行。FR-007、FR-009、AC-03、AC-04-R、AC-04-N。
- [ ] T014 [P] [US3] 在 `cmd/claw/main_test.go` 调整 TestCLIInputs、TestCLIConfiguration 两处旧默认预期。核对两次独立写入与实际读取、CHANGED、DECOY、旧同 ID、缺匹配和显式参数矩阵。验证不读配置、不外联和规划计数。FR-006、FR-007、AC-04、AC-04-R、SC-01。
- [ ] T015 [US3] 在 `cmd/claw/main_test.go` 增加建根、写入、关闭、开根失败与取消、清理失败的可控用例，记录模型调用、关闭顺序、退出码、残留和重试。FR-006、FR-010、AC-04-N、SC-02。
- [ ] T016 [US3] 在 `cmd/claw/main_test.go` 通过双协议回环服务验证正常天气、主动点名 read_file 后同批天气、配置与协议错误。按计划第 4 节核对 ID、分组、访问记录及脱敏，区分协议拒绝和工具失败。FR-008、FR-009、AC-04-R、AC-04-N、SC-03。
- [ ] T017 [US3] 在 `cmd/claw/main.go` 按参数个数装配。无参独占临时根，写入并关闭样例，启动前开根，工具和引擎共用 workDir。按实例登记关闭，清理后决定退出码。保留其他入口配置和工具隔离。FR-006、FR-007、FR-008、FR-010、SC-01、SC-02、SC-03。
- [ ] T018 [US3] 在 `cmd/claw/main.go` 复用假模型，隔离规划和行动。首轮发出对应调用，次轮仅取本次调用之后同 ID 的 user 观察。执行 T013 至 T016 的测试，核对 stdout、stderr、退出码及每项调用次数。FR-006、FR-007、FR-009、AC-04、AC-04-R、AC-04-N。

## Phase 6 · 自测和集成

- [ ] T019 按 `specs/004-tool-registry/plan.md` 的验证段执行构建、`go test ./internal/tools -v`、`go test ./...` 和离线 `go run ./cmd/claw`。复核第 06 步的 R1 样例。保存十项编号的自测依据、改动清单与隔离补丁，包含新增文件，禁止提交或推送。
- [ ] T020 集成时按 `specs/004-tool-registry/plan.md` 从登记基线用临时索引生成未提交候选树，复核实际路径、三份原文及摘要。在同版候选重跑 T019，并逐项绑定候选、配置和环境，提交影响与检查证据。有缺证或不符时如实报告。

## Dependencies & Execution Order · 依赖与验证顺序

T001 → T002 → T003 → T004 与 T005 → US1 → US2 与 US3 的测试准备 → US3 装配及验证 → T019 → T020。T017 等待 T012 至 T016 全部完成。同一路径按编号串行。标有 [P] 的任务可在各自前置完成后并行准备。

- US1 的 T006 与 T007 可并行。T008 后可独立验证最小分发闭环。
- US2 的 T009、T010 共用测试文件，按序编写。US1 完成后可与 US3 的 T013 并行准备，文件闭环用真实注册表单独验收。
- US3 的 T013 与 T014 可并行。T014 至 T016 共用测试文件，T017 与 T018 共用入口文件，各自串行。

## Implementation Strategy · 证据归组

以一次运行的工具分发为一个完整影响项，涵盖计划中的十个路径，记录调用方和保留行为。下面七个功能编号各登记一次，子场景收在对应证据内。

| 类型 | 编号 | 核对内容 |
| --- | --- | --- |
| direct | AC-01、AC-02、AC-04 | 登记与执行计数、限读与字符判据、当次标记和观察替换 |
| regression | AC-01-R、AC-04-R | 替身和精确键、显式参数、规划隔离、双协议天气与消息分组 |
| negative | AC-03、AC-04-N | 拒绝后恢复、批次、上限、初始化和必须停止的异常 |

安全证据另按 SC-01 根与权限、SC-02 读取量与释放、SC-03 零访问与脱敏归档。保存构建、测试、架构自检和安全自检结果。命令成功不能替代实际访问记录、释放顺序或结果关联证据。

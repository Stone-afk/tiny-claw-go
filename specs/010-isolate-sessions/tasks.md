# STON-76 会话隔离与短期工作记忆任务

v1 · 2026-12-17 · 按同目录 `spec.md`、`plan.md`、`data-model.md` 和 `contracts/session.md` 执行。所有操作使用独立工作树。每个故事先写能暴露旧行为的测试，再实现并回归。

## 第一阶段　准备

- [ ] T001 在规格提交上核对 `go.mod` 与 `internal/engine/loop.go`，定位所有引擎构造和 Run 调用点，确认 Go 1.25 及离线测试依赖可用。

## 第二阶段　基础会话

- [ ] T002 在 `internal/context/session_test.go` 覆盖首次并发查找、同 ID 换目录、跨管理器隔离、时间戳、批量追加及并发读取副本。
- [ ] T003 在 `internal/context/session.go` 实现持锁的 GetOrCreate、Append 和完整历史快照，遵守 `data-model.md` 的 `SessionManager.sessions`、`Session.ID`、`Session.WorkDir`、`Session.CreatedAt`、`Session.UpdatedAt`、`Session.history` 约束。

## 第三阶段　US1 两轮追问和目录隔离（P1）

独立验收以两个会话各两轮的系统提示、实际读取结果和回报为准，覆盖 FR-01、03、05 及 SC-01。

- [ ] T004 [P] [US1] 在 `internal/engine/session_test.go` 写 TestSessionIsolation。复用一个引擎，用脚本化假 Provider 保存每次请求副本，真实读取两份 `marker.txt`，逐条比对“海盐”“梅子”、系统规则、调用 ID、结果顺序及第二轮历史，双向检查无泄露。
- [ ] T005 [P] [US1] 在 `internal/feishu/bot_test.go` 用内存事件和假发送器验证两群连续会话、工作区选择及回报归属，覆盖无效事件不进入会话。
- [ ] T006 [US1] 在 `internal/engine/loop.go` 迁移 Run 签名，按会话目录生成 System 和取得 Registry，传给对应批次并正确回收资源。按 `contracts/session.md` 追加规划文本、最终回复、完整调用组及保序结果，避免重复回写。
- [ ] T007 [P] [US1] 迁移 `cmd/claw/main.go`、`cmd/claw/reporter.go` 的普通、并行读和本地演示路径。先取得会话再追加提问，保留各模式现有工具及输出。
- [ ] T008 [P] [US1] 迁移 `internal/feishu/bot.go`、`internal/feishu/sample.go` 和 `cmd/claw/feishu_demo.go`。按群复用管理器中的会话，传入可信目录，保持样例只读。
- [ ] T009 [US1] 同步 `internal/engine/engine_test.go`、`internal/engine/loop_test.go`、`internal/engine/reporter_test.go` 及所有受影响的入口测试。以不同会话保留原全新历史断言，以同一会话验证追问，重跑两入口回归。

## 第四阶段　US2 同会话整轮串行（P1）

独立验收要求阻塞 A 第一问时，A 第二问未入账，B 能完成。覆盖 FR-02、05 及 SC-02。

- [ ] T010 [P] [US2] 在 `internal/engine/session_order_test.go` 写 TestSessionRunOrdering。走实际入站处理路径，用通道屏障控制并发，记录入账、模型调用和回复次序。验证同 ID 全程不穿插、异 ID 有重叠及失败后可继续。
- [ ] T011 [P] [US2] 在 `internal/feishu/bot_test.go` 验证接纳顺序、快速应答、等待期间取消、后续请求可继续、Wait 收尾及跨群并行。
- [ ] T012 [US2] 在 `internal/context/session.go` 提供按会话的整轮串行机制，按 `data-model.md` 的生命周期处理排队、取消和释放，避免持历史锁执行外部调用。
- [ ] T013 [US2] 在 `internal/feishu/bot.go` 校验后先排队再异步处理，并在 `cmd/claw/reporter.go`、`cmd/claw/main.go` 和飞书入口统一将用户 Append 与整个 Run 放入同一串行区间。

## 第五阶段　US3 六条工作记忆（P2）

独立验收逐项比较窗口与原历史，覆盖 FR-04、05 及 SC-03。

- [ ] T014 [P] [US3] 在 `internal/context/session_test.go` 写 TestWorkingMemoryBoundary，覆盖空、非正、等长、超长、十二取六、并发结果中间切入、连续及全孤立结果、普通用户消息、保留完整调用组及副本修改。
- [ ] T015 [P] [US3] 在 `internal/engine/session_test.go` 捕获长历史上的首个请求及后续工具轮，断言一次 System、六条内含最新提问、本轮完整配对且完整历史未被裁剪。
- [ ] T016 [US3] 按 `contracts/session.md` 在 `internal/context/session.go` 实现 GetWorkingMemory 的截断和边界清理，在 `internal/engine/loop.go` 仅于 Run 开始取六条。回归未截断及包含规划的路径。

## 第六阶段　整体验证

- [ ] T017 在 `internal/engine/loop_test.go` 回归取消、八次上限、失败批次与逆序完成，核查下一轮没有悬空结果或未配对调用。复查 `internal/feishu/report_privacy_test.go` 的回报与日志约束。
- [ ] T018 按 `specs/010-isolate-sessions/quickstart.md` 在同一候选上核实三个指定测试、`go test -race ./...` 与 `go build ./...`，回报提交、Tree、结果及任何缺口，覆盖 SC-04。禁止访问线上模型或飞书。

## 依赖与交付顺序

T001 → T002–T003 → US1 → US2、US3 → T017–T018。首个可演示增量为 US1 双目录两轮对话。US1 可并行写 T004 和 T005，T006 后可分别迁移 T007 与 T008。US2 可并行写 T010 和 T011，US3 可并行写 T014 和 T015。US2 与 US3 修改同一会话文件时顺序集成。三项均为本单验收范围。

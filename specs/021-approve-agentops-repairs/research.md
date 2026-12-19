# STON-91 v1 · 基线与取舍

采用第 21 讲交付提交 `05ee99809b9ae29f936e856433f067740e49aeca`，Tree `f759d1a90f67014a0243512e1d9e1c1ed73ffb22`。开工时远端 main 缺少第 20、21 讲入口，本地同名开发分支含额外历史。以下判断来自交付版源码。

| 问题 | 已有证据 | 选择与理由 |
| --- | --- | --- |
| 消息是否需另开解析链 | `internal/feishu/bot.go` 已有 Sender、SDK 回调、事件校验、文本解码、Reporter 和审批分流 | 保留一条回调链，增加按 Session 创建 Engine 的入口。复制 handler 会让本机测试绕过真实校验。 |
| 如何保证到达次序 | `internal/engine/loop.go` 的 Enqueue 同步向 Session 占位，Run 自行开关工作区 Registry | 在回调中顺序占位，后台只执行返回的任务。后台再排队会让调度顺序影响先后，双重排队会自锁。 |
| 如何防止批准串用 | `internal/feishu/approval.go` 已用随机申请号，旧 Middleware 的目标是颜色示例。工具编号可能重用 | 抽取通用等待逻辑。以群和调用编号区分活动申请，继续使用新鲜申请号关联回复。只凭旧调用编号无法区分迟到的授权。 |
| 怎样取得执行证据 | `internal/tools/registry.go` 保留原编号并记录 intercepted，`internal/observability/tracker.go` 向绑定 Session 累计用量 | 复用现有执行层，逐项比对回执、文件与计数。群里的进度提示无法证明执行成功。 |
| 怎样隔离练习范围 | `cmd/claw/main.go` 已有真实 Provider 装配，同时启用计划写入与命令工具 | 复用模型工厂，单独配置演练工具，关闭计划模式。真实 SDK 和模型客户端在边界可替换，无需部署。 |

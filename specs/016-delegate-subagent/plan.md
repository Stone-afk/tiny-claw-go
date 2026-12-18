# Implementation Plan · 只读子助手

STON-86 · 第 17 讲 · v1 · 2026-12-19 · `agent/lead/ston-86` · [需求](spec.md)

基线为 STON-85 的远端提交 `c4da3e7a54cfd0d5e5228b6173202bef6af10f44`，Tree 为 `8f6708f5a92591dc06e6295ad2c5680e34f9f014`。当前主分支尚无该中间件。

## Summary

主注册表把一次委派当作一次普通工具调用。子助手复用同一模型，在本地历史上执行受限读取。主助手凭最终文本决定如何写报告。[取舍](research.md)说明为何单独计轮和装配工具。

## Technical Context

Go 1.25 单模块 CLI，依赖现有 Provider、Compactor、Registry 和标准库。单次委派至多十次 Generate。子记录仅驻留内存。每轮按请求预算压缩，独立读取复用现有并发调度。用脚本模型、临时工程和竞态检测验证，见[验收指南](quickstart.md)。

## Constitution Check

设计前后均核对了项目宪章，目前是未填模板。已按工单核对既有入口、最小权限、脱敏、预算、并发收尾及离线验证要求。保留主循环参数与默认行为，无新增依赖或迁移。

## Project Structure

### 工具与错误 · FR-001、FR-003

在 `internal/tools/subagent.go` 实现 [AgentRunner 与工具契约](contracts/subagent.md)，只依赖工具侧接口。解析合法任务后同步调用 runner。缺少必要依赖时安全失败。保留底层错误链，禁止返回错误字符串加 nil。通过已有 `Registry.Execute` 生成带原 ID 的失败结果，保持现有错误脱敏。

### 子循环 · FR-002、FR-004、FR-005

在 `internal/engine/loop.go` 增加 `(*AgentEngine).RunSub`，使用[局部记录](data-model.md)。仅以固定角色说明和任务创建历史。角色要求带出处和结论。不要经过主 Session、项目提示拼装、Thinking 或新的模型客户端。

1. 每轮检查取消，取子表定义。按 `session.NewCompactor(e.MaxRequestBytes, 6)` 压缩，在 `EstimateBytes` 仍超限时停止。只向 `e.provider.Generate` 传压缩视图和子定义。检查错误、取消、空指针及助手角色。
2. 没有工具调用即返回文本。有调用则只用子表调度，禁止回落主表。复用 `executeBatch` 的并发、ID 校验与等待逻辑，每批使用独立额度。按索引将助手调用与带原 ID 的观察成组追加到局部历史。子工具失败由 `RecoveryManager.AnalyzeAndInject` 补充提示，允许下一轮恢复。
3. 每次 Generate 算一轮。第十轮仍发起工具时在本批收尾后返回可识别的轮次错误。取消一路传到模型和工具，等待已启动读取返回再退出。主循环仍按原工具和轮次上限执行。
4. 可选进度接收器只报告子任务标签和状态。若复用批处理，在引擎侧适配回调，保持 nil 可用，避免将子正文写到主会话或终端。

### 命令行装配 · FR-003、FR-006

在 `cmd/claw/main.go` 现有 `planMode` 分支内复用已经校验的工作区。主表保留原工具和规则。另建子表，用 `tools.NewReadFileTool(dir)` 创建独立读取器，沿用 `os.Root` 和相对路径检查。子表只注册该读取器，用 `Use` 限定只读。所有准备工作完成后创建引擎，最后只向主表注册引用此引擎的委派工具。首次运行前冻结注册，结束或失败时由宿主关闭句柄。

将这段装配做成可注入脚本模型的函数，供 CLI 测试直接调用。普通天气、echo、只读演示和飞书入口保持原权限。主表拒绝委派和子表拒绝读取时均验证零执行。

### 验证与交接 · FR-001 至 FR-006

测试放在 `internal/tools`、`internal/engine`、`cmd/claw` 对应包。按[任务清单](tasks.md)核对 `TestSubagentDelegation` 的请求及磁盘证据，再验证逆序完成、拒绝、取消和预算。提交候选后双 QA 和双安全按同一 Tree 各自验证并交换反例复验。版本变动后按新 Tree 复验。

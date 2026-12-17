# STON-79 阶梯式上下文压缩实施方案

v1 · 2026-12-18 · `agent/lead/ston-79` · [需求](spec.md) · 基线 `ad778f96abac8de315f3a6638db30b5ecfe03163`

## Summary

每次调用模型前，从会话建立一份有界请求。一次按位置和角色精简后，用相同口径重算字节数。超出本地上限就返回错误。思考、行动和后续轮次共用该路径。

## Technical Context

Go 1.25 单模块，复用 `session.Session`、`schema.Message`、`provider.LLMProvider` 和已有测试替身，仅需标准库。每次最多处理一条系统提示和 20 条历史，逐条遍历消息与调用，头尾按字节定位并只在切点附近校正。沿用内存会话、运行级系统提示、现有工具执行与取消语义。

## Constitution Check

设计前后核对 `.specify/memory/constitution.md`，该文件仅有模板。设计遵循子单的字节口径、只读会话和离线验收要求。无新增模型请求、持久写入、外部依赖或协议改动。

## Project Structure

### 消息精简与计量（FR-02 至 FR-05）

在 `internal/context/compactor.go` 按 [接口约定](contracts/request.md) 提供构造函数、Compact 与公共估算逻辑。低于阈值直接返回只读输入。达到阈值时复制外层消息，分界为 `max(0, len(msgs)-retainLastMsgs)`，从分界开始受保护。任何位置的 System 与普通用户输入不变。

| 角色 | 早期 | 保护区内 |
| --- | --- | --- |
| 带 ToolCallID 的 RoleUser | 大于 200 字节换为原长度说明 | 大于 1000 字节保留首尾并标记省略量 |
| RoleAssistant | 大于 200 字节折叠正文，保留全部调用 | 原样 |

对有效 UTF-8，头段终点从 500 向左、尾段起点从原长减 500 向右，找到合法字符起点。用尾段起点减头段终点计算省略字节数。标记也计入预算，即使精简结果略长也只处理一次。

### 生成请求与拒发（FR-01、FR-06）

在 `internal/engine/loop.go` 复用本次 Run 唯一的系统提示，移除只在开头取六条再不断追加的请求缓存。每次 Generate 前统一调用 `s.GetWorkingMemory(20)`，前置 System，精简并重算。引擎可配置上限同时用于触发与发送判断，默认 3000、保护六条。仅重算值大于上限时拒绝当前阶段，错误包含估算与上限。

非空 Thinking 正文先按原逻辑追加一次，Action 再取窗口。工具调用与全部真实结果仍按批写入 Session。后续轮次始终从原件重算。保留思考阶段无工具、行动定义、原有取消、资源关闭与八次调用上限。调整 `internal/engine/session_test.go` 的旧六条假设，不削弱窗口与历史断言。

### 证据与交接（FR-07）

[依据](research.md) 和 [数据约束](data-model.md) 记录取舍。[离线验证](quickstart.md) 给出指定测试、全量回归、预期和第 13 讲交接。实施顺序见 [任务](tasks.md)。开发提供候选提交或 Tree 后，双 QA 在各自工作树核对同版、独立验证并交换反例复验。

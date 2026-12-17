# STON-47 · 输出通道接口与本地验证

[返回功能规格](../spec.md) · 第 09 步 · v2 · 2026-12-17

本页保留工单指定的实现约束和复验入口。第 08 步基线为 `f387af2f1f610ba169224c0a67fb4c2f11988ca1`。以下步骤用于本地验证，不代表实际部署或技术批准。

## 一次运行的输出通道

**FR-01、FR-02**　在 `internal/engine/reporter.go` 定义以下接口。所有调用点和测试使用 `Run(ctx, prompt, reporter) error`。终端和飞书分别接收事件。传入 `nil` 时正常运行，调用方无需为关闭汇报提供空实现。

```go
type Reporter interface {
    OnThinking(ctx context.Context)
    OnToolCall(ctx context.Context, name, args string)
    OnToolResult(ctx context.Context, name, result string, isError bool)
    OnMessage(ctx context.Context, content string)
}
```

- 启用规划时在开始前触发 `OnThinking`，仅展示状态。每段非空 Action 文本均触发 `OnMessage`，包括同轮带工具请求的阶段说明。
- 每个工具执行者在调用前报告 `OnToolCall`，返回后报告 `OnToolResult`。并发读取时回调可以交错，接收方须支持并发。开始后因取消未实际执行的操作不得伪造结果。
- **FR-03**　成功和失败的预览均为有效 UTF-8，包含截断标记时总长仍不超过 200 字节。飞书成功可只发状态，失败可附预览。不得用显示预览替换模型的 Observation。模型收到工具层原有输出，按请求顺序与调用 ID 配对。只读批次并发、混合批次串行、每次运行八次调用上限、取消和等待已启动任务退出的规则保持不变。

## 消息入口与生命周期

**FR-04**　`internal/feishu/bot.go` 使用 `github.com/larksuite/oapi-sdk-go/v3` 的 `v3.5.3`。使用 SDK dispatcher 注册 `OnP2MessageReceiveV1`，通过 `httpserverext` 接入 `POST /webhook/event`。按配置使用 SDK 的 verify token 和 encrypt key。接入验证通过才原样返回 challenge。只处理字段齐全的 text 事件，提取非空 chatID，使用 `encoding/json` 解码嵌套 content 中的 text。空白检查不得改写合法原文。

**FR-05**　每次 Run 新建绑定原 chatID 的 FeishuReporter，注入并发安全的文本发送器。共享 Engine 不保存本次目标。任务从服务生命周期派生 context 并设超时，启动后立即确认，回调结束不取消任务。服务取消和任务到期时应能等待退出。发送错误单独记录阶段与错误类型，避免凭据、原始正文、回答和内部思考进入日志。

**FR-06**　`cmd/claw` 保持离线终端模式。飞书演练使用独立 Registry，只注册固定在临时样本根目录内的 `read_file`。工具发现与实际分发都应受限。下阶段 PromptComposer 可在 Run 初始化历史处接入，继续复用两个入口。

## 本地验收

使用 httptest 或本地回环、假身份、脚本模型及假发送器。不得创建外部机器人、监听公网、调用线上模型或向真实会话发送消息。测试使用可控阻塞和退出信号，失败路径也要解除阻塞并等待任务结束。

| 编号 | 输入与断言 | 复验入口 |
|---|---|---|
| AC-01 | challenge 原值返回。阻塞模型时 HTTP 已返回 200 且尚无外发。放行后 chat_test_A 依次收到“开始 read_file”“read_file 成功”和包含 `demo-release=blue` 的回答。 | `TestReadAndRoute`、`TestFeishuDemo` |
| AC-02 | 同一 Engine 处理 A、B，B 包含引号和换行。两个请求获确认后先放 B，再放 A。逐条核对 chatID、阶段说明、原文和消息数。 | `TestReadAndRoute` |
| AC-03 | 为成功、失败分别核对显示预览和 Observation。用 199 个 ASCII 字节接汉字及后缀，另测 200、201 字节及无效 UTF-8。核对空文本、阶段文本及逆序完成时的结果归属。 | `TestReporterParallelPreviews`、`TestPreview`，补充边界样本。复用 `TestActionBatch` 的受控放行方式核对逆序，不能从并发本身推断完成次序。 |
| AC-04 | 覆盖空事件、字段缺失、非 text、错误 JSON、空白文本、错误凭据。启用加密后拒绝明文和未签名密文，合法签名样例执行一次。无效事件均零执行、零外发。 | `TestRejectedEvents`、`TestEncryptedCallback` |
| AC-05 | 分开验证服务取消、到期退出和投递失败。在开始回调取消，验证无工具执行或虚构结果。核对错误记录脱敏。 | `TestTaskLifetime`、`TestDeliveryFailure`，补充取消反例 |
| AC-06 | 分别伪造 `bash`、`write_file`、`edit_file`，拒绝后保留调用 ID。绝对路径和上级路径不得越界。回读样本不变，回归 nil Reporter、离线三读与已有终端入口。 | `TestSampleReadOnly`、`TestReadObservation`、`TestCLIInputs` 及全量回归 |

从模块根运行以下命令。交接时记录实际提交和 Tree、接口与路径、事件顺序、各项结论及未验证范围。

```sh
go test -race ./internal/feishu ./internal/engine
go test ./...
```

可选的本机演练命令为 `LLM_PROTOCOL='' CLAW_LOCAL_DEMO=feishu go run ./cmd/claw`。

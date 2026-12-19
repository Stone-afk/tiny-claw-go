# STON-91 v1 · AgentOps 入口契约

## 配置与收发

- `go run ./cmd/agentops` 使用 net/http 监听 `:48080`，由现有 SDK dispatcher 经 `httpserverext.NewEventHandlerFunc` 处理 `POST /webhook/event`。保留挑战验证、普通事件令牌核对与加密校验。
- 从环境读取 `FEISHU_APP_ID`、`FEISHU_APP_SECRET`、`FEISHU_VERIFY_TOKEN`、`FEISHU_ENCRYPT_KEY`。前三项非空，按飞书订阅配置设置加密密钥，启用加密时拒绝明文或错误密文。发送使用 SDK 消息客户端，按 chat_id 投递 JSON 编码的文本。传输错误及平台业务失败均向发送调用方返回失败。
- 模型沿用 `provider.FromEnv` 的 `LLM_API_KEY`、`LLM_MODEL`、`LLM_PROTOCOL`、`LLM_BASE_URL` 规则。应用密钥、令牌和模型密钥不进入日志、文档样例或群消息。
- 本版约定用 `FEISHU_APPROVER_OPEN_ID` 指定审批人，`AGENTOPS_WORKSPACES` 为受信群 ID 到既有独立工作区路径的 JSON 对象。启动校验非空、目录及追踪可用，拒绝未知群。不可由消息指定目录或身份。测试只注入假值。

## 文本与效果

- 普通 `im.message.receive_v1` 的 `message_type` 为 `text`，用标准 JSON 解码 `message.content` 中的 text。请求及时响应，进度、申请和结果仅发回原群。
- 口令为 `approve <申请号>` 或 `reject <申请号>`。只认可当前群指定用户的可信事件。申请号使用通知里本次生成的值。申请展示工具、目标和本次具体变更，模拟重载必须标明模拟。
- `read_file` 限工作区。`edit_file` 在审批后按 `path`、`old_text`、`new_text` 执行样例配置替换。`simulate_reload` 获准后只加内存计数。失败回执保留原 ToolCallID、IsError 与原因，禁止从审批文字推断执行成功。

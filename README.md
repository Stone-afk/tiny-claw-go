# tiny-claw-go

## 本地飞书演练

在模块根目录运行以下命令。演练用内存中的 HTTP 请求访问 `POST /webhook/event`，不监听端口，也不连接飞书或外部模型。

```sh
LLM_PROTOCOL='' CLAW_LOCAL_DEMO=feishu go run ./cmd/claw
```

脚本模型通过唯一注册的 `read_file` 读取临时样本目录的 README.md。模拟发送器在终端显示三条发往 `chat_test_A` 的消息，依次为开始读取、读取成功、`demo-release=blue`。退出前等待任务结束并清理样本。

运行 `go test -race ./internal/feishu ./internal/engine` 可复验双会话隔离、回调校验、超时取消和工具结果预览。

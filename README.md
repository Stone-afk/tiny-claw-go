# tiny-claw-go

## 本地飞书演练

在模块根目录运行以下命令。演练用内存中的 HTTP 请求访问 `POST /webhook/event`，不监听端口，也不连接飞书或外部模型。

```sh
LLM_PROTOCOL='' CLAW_LOCAL_DEMO=feishu go run ./cmd/claw
```

脚本模型通过唯一注册的 `read_file` 读取临时样本目录的 README.md。模拟发送器在终端显示三条发往 `chat_test_A` 的消息，依次为开始读取、读取成功、`demo-release=blue`。退出前等待任务结束并清理样本。

运行 `go test -race ./internal/feishu ./internal/engine` 可复验双会话隔离、回调校验、超时取消和工具结果预览。

## 普通终端任务的工作区规则

在启动目录执行 `go run ./cmd/claw '检查接口约定'`。普通任务（含离线回显）只从 `./workspace` 读取规则。可选的 `workspace/AGENTS.md` 写项目约定。技能放在 `workspace/.claw/skills/` 的任意层级，文件名为 `SKILL.md`，例如 `workspace/.claw/skills/review/SKILL.md`。

```markdown
---
name: review
description: "复核接口返回字段时使用"
---
检查 code 和 message 字段。
```

头部从第一行开始，两个分隔行各自独占一行，支持 LF 和 CRLF。名称和描述必须是非空字符串。当前只列名称和描述，正文不会发给模型。加载规则不会执行命令或增加工具权限。

每次任务开始时，系统消息按内置规则、项目约定、完整相对路径升序的技能条目组装，后接原始用户任务。任务期间沿用同一份规则，下次任务才读取变化。缺少工作区时保留内置规则，不创建目录或向上查找。跳过符号链接、非普通文件、不可读文件及无效头部。

无参数的离线三文件读取、本地操作、编辑与飞书演示保持隔离，不加载启动目录或工作区的规则。演示工具只使用各自的临时样本。

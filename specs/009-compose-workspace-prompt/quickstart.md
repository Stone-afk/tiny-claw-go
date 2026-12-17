# 离线验收指南

使用 Go 1.25 和已缓存的依赖，在独立工作树的项目根执行。以下是集成后的验收命令。纯文档提交尚未包含新增测试。

```sh
export GOPROXY=off GOTOOLCHAIN=local LLM_PROTOCOL= CLAW_LOCAL_DEMO=
go test -count=1 -v ./internal/prompt ./internal/engine ./cmd/claw ./internal/feishu
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./...
```

| 场景 | 准备与观察 | 合格条件 |
| --- | --- | --- |
| AC-01、AC-02 | 在临时目录按[约定](contracts/workspace.md)建样例，启动目录另设 OUT。用假模型记录首两条消息，再移走工作区重跑。 | 内置规则、项目规则、zebra、alpha 依次出现。没有 OUT、A1 或 B1。第二次只保留内置规则。 |
| AC-03 | 首次请求回调中更新项目规则和描述，模拟一次工具调用，再次发起任务。 | 开启规划时前四次请求开头完全相同，关闭规划时前两次相同。两种情况下下一次任务开始即更新，结果与调用 ID 配对。 |
| AC-04、AC-05 | 用预取消任务、链接根、链接子目录、坏头部、管道与正常兄弟文件作对照。 | 预取消时读取与调用计数均为零。其余反例不阻塞，正常兄弟文件保留，根无效时仅用内置规则。 |
| AC-06 | 在各演示标签同名目录放置诱饵，检查离线回显、三文件读取和本地飞书样例。 | 不加载诱饵，不改变操作集合，读取结果保持原顺序，进度无额外规则文本。 |

可额外运行下列命令检查普通终端入口。离线回显只能验证入口，不能代替对请求内容的断言。

```sh
LLM_PROTOCOL= CLAW_LOCAL_DEMO= go run ./cmd/claw 'offline'
```

应看到原任务 `offline`。验收证据记录实际提交、Tree、用例名和失败差异，避免粘贴项目规则或密钥。

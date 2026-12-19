# 委派契约与第 18 讲接入点

STON-86 · v1

## 模型可见接口

主表工具 `spawn_subagent` 要求对象参数，其中 `task_prompt` 是非空字符串。拒绝缺失、null、非字符串、纯空白和无效 JSON，拒绝时不调用 runner。工作区、工具集和进度接收器由宿主决定。

```json
{"task_prompt":"从 docs/index.txt 查找发布号，仅返回证据相对路径与 release 行。"}
```

主调用 `D` 的成功回执示例为 `legacy/build.txt 中 release=DEMO-17`。子工具仅有 `read_file`，路径相对于可信工作区。失败用各自的调用编号归属。对不存在的文件，子助手可收到查找提示。对整次委派失败，主回执 `ToolCallID=D`、`IsError=true`，不得携带原始模型错误、私有标记或绝对路径。

## Go 边界

```go
// internal/tools/subagent.go
type AgentRunner interface {
    RunSub(ctx context.Context, taskPrompt string, childRegistry Registry, reporter SubagentReporter) (string, error)
}
```

`SubagentReporter` 放在工具侧，允许 nil。可只声明现有 Reporter 的 OnToolCall、OnToolResult 两个方法，签名与 `internal/engine/reporter.go` 一致。引擎用相同的命名参数类型实现接口。进度标明 `[Subagent]` 和可信工具名、结果状态，避免转发文件正文和参数。工具实例通过构造函数注入 runner、子表及可选进度接收器。引擎借用子表，生命周期由宿主负责。

## 共用模型

`internal/provider/interface.go` 定义 `LLMProvider.Generate`。`cmd/claw/main.go` 选择模型后传给 `engine.NewAgentEngine`，后者通过 `internal/engine/loop.go` 的 `NewWorkspaceEngine` 设置 `AgentEngine.provider`。第 18 讲可在构造引擎前包装一次该 Provider，主子请求都经过同一实例。不要在工具中另建模型客户端。

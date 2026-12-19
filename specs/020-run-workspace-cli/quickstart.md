# STON-90 v1 · 离线验收与交接

在应用模块根使用支持竞态检测的 Go 1.25 环境，先备齐模块依赖。以下是验收步骤及预期，实测结果由开发与 QA 在工单记录。

```sh
go test -race -count=1 -v -run '^TestCLICounterRepair$' ./cmd/claw
go test -race -count=1 ./cmd/claw ./internal/engine
go build ./cmd/claw
go run ./cmd/bench -offline
```

- 核对临时模块中的 `go.mod`、`count.go`、`count_test.go`，以及运行生成的 `PLAN.md`、`TODO.md` 和 `.claw/traces/trace_*.json`。临时项目由测试清理，清理前回读证据。
- 临时模块两次均执行 `go test -race -count=1 ./...`。修前要求非零并出现竞争诊断，修后要求 0、返回值 1000 且无竞争。另查复测失败不勾选、续做不覆盖计划和请求失败留痕。
- 每次运行仅新增一个 JSON，结构示意为 `Agent.Run → Turn-N → LLM.Action / Tool.Execute`。核对各层起止时间、状态和工具名。账单示例按 deepseek-flash 教学费率，若 9 次各输入 100、输出 20，则总输入 900、输出 180，合计 0.0001620 CNY。以当次实际调用数复算。
- 编译与回归应通过，bench 的离线示例应为 2/2。不要把构建产物、临时项目或追踪加入应用仓库。

## 真实调用说明

仅供获授权时使用。按 [CLI 契约](contracts/cli.md) 配置环境变量后，调用形式为 `go run ./cmd/claw -dir <授权工作区> -session lesson21 -prompt <任务文本>`。将尖括号内容替换为带引号的实际值。真实调用可能产生费用，本轮不执行。

第 22 讲可复用会话队列、Provider 与 CostTracker、按目录注册的工具、计划提示、AgentEngine、Reporter 接口与 Trace。群聊接入需另接事件路由、群聊 Reporter 和审批流程，不复用验收脚本。

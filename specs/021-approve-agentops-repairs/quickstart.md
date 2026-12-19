# STON-91 v1 · 本机验收与启动

在模块根使用 Go 1.25 和已备齐的依赖。以下为预期，实际结果随候选提交记录在工单。

```sh
go test -race -count=1 -v -run '^TestAgentOpsApprovalFlow$' ./cmd/agentops
go test -race -count=1 ./internal/feishu ./cmd/agentops
go build ./cmd/...
```

1. 用 t.TempDir() 创建独立工作区。`AGENTS.md` 与 `.claw/skills/ops_troubleshoot/SKILL.md` 提示先读日志再查配置。`error.log` 仅含虚构的 `unknown directive "locat"`，`nginx.conf` 仅含拼错的一行。测试通过 httptest 走正式 handler，使用假事件、身份、发送传输与模型。
2. 发送“分析样例 502”，拦住模型时验证回调已能返回。收到 A 后回读原字节，按当次编号批准编辑。收到 B 时断言文件仅有下列变化，再拒绝 B。核对原调用编号、拒绝原因、零次模拟重载和原群最终消息。
3. 清理前保存一次匿名聊天、文件差异、模型各次输入与输出用量及费用、`.claw/traces/trace_*.json` 相关节点摘要。核对读取顺序、编辑成功、重载 intercepted、各节点结束及会话增量。账单使用实际假模型用量和现有教学费率。
4. 另验编辑拒绝、错误群和身份、重复或迟到答复、通知失败、取消、超时、两群反序完成与同群排队。核对待审清空及后台任务退出。

```diff
-locat / {
+location / {
```

## 入口用法

- CLI 在已授权的工作区运行 `go run ./cmd/claw -dir <工作区> -session lesson21 -prompt <任务文本>`。
- 评测命令为 `go run ./cmd/bench -offline`。
- 飞书按[入口契约](contracts/agentops.md)配置环境后运行 `go run ./cmd/agentops`。

本轮仅执行上方本机测试与构建。三个启动命令仅供交接，不部署、不使用真实凭据、不连接外部群组、模型或运维服务。
